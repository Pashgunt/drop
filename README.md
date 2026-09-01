# ldrop

Peer-to-peer file and folder transfer over the LAN. Devices discover each
other via mDNS; the transport is HTTP/3 over QUIC; folders are streamed
as `tar` compressed with LZ4.

## Features

- Send multiple files and folders in a single session.
- Folders stream as `tar` over `lz4` — no buffering, memory stays flat
  regardless of tree size.
- Explicit confirmation on the receiver (`accept` / `reject`).
- Cancel both active sends and active receives.
- Progress, speed, ETA (percentage for files; bytes-over-time for folders).
- QUIC/HTTP3 transport tuned for LAN throughput (8 MiB / 32 MiB flow-control
  windows, 7 MiB UDP socket buffers).
- Stable per-device TLS identity + first-use fingerprint pinning (TOFU) —
  known / NEW / !! CHANGED badge on every offer.
- SHA-256 verification of every file with resumable downloads via `.part`
  staging + HTTP Range.
- Zip-slip protection during archive extraction.
- Structured logging via `log/slog`.

## Install

```sh
make build
```

Or directly:

```sh
go build -o ldrop .
```

Requires Go 1.26+.

### Cross-compile a release

Pure Go — no CGO needed. Build all supported OS/arch binaries into `dist/`:

```sh
make release
```

Produces:

```
dist/ldrop-macos-arm64
dist/ldrop-macos-amd64
dist/ldrop-linux-amd64
dist/ldrop-linux-arm64
dist/ldrop-windows-amd64.exe
dist/ldrop-windows-arm64.exe
```

## Platform notes

`ldrop` runs on macOS, Linux and Windows. The transport (QUIC over UDP,
mDNS, `tar+lz4`) is identical on every platform; the notes below cover
per-OS quirks.

### Windows

- On first run, Windows Defender Firewall prompts for UDP access. Allow
  it for private networks; without it, mDNS discovery is blocked.
- OS notifications use a PowerShell balloon (`System.Windows.Forms.NotifyIcon`).
  No extra software required.
- Filenames arriving from macOS/Linux are sanitized on extraction —
  reserved characters (`< > : " | ? *`) become `_`, and reserved device
  names (`CON`, `PRN`, `NUL`, `COM1`…`LPT9`) are prefixed with `_`.
- TUI works best in Windows Terminal; the legacy `cmd.exe` may render
  borders and colors imperfectly.
- Config editor: `notepad` unless `%EDITOR%` is set.

### Linux

- OS notifications require `notify-send` (usually the
  `libnotify-bin` / `libnotify` package).
- For LAN-speed throughput, raise the UDP receive/send buffer limit
  (default is typically 208 KiB):

  ```sh
  sudo sysctl -w net.core.rmem_max=7340032
  sudo sysctl -w net.core.wmem_max=7340032
  ```

  Persist by adding both lines to `/etc/sysctl.d/99-ldrop.conf`. If not
  raised, `ldrop` still works — you will just see a `udp read buffer not
  raised` warning in the log and slightly lower peak throughput.
- Config editor: `$EDITOR` (falls back to `vi`).

### macOS

- OS notifications require `terminal-notifier`
  (`brew install terminal-notifier`).
- The kernel already allows large UDP buffers by default; no tuning
  needed.
- Config editor: `$EDITOR` (falls back to `vi`).

## Usage

Just run:

```sh
./ldrop
```

CLI flags:

- `-config <path>` — config file path (default: OS-specific config dir).
- `-d <dir>` — override download dir for this run.
- `-n <name>` — override device name.
- `-p <port>` — override UDP port (`0` = OS picks).
- `-repl` — use the classic line-based REPL instead of the TUI.
- `-v` — verbose (debug) logging.

### Terminal UI

`./ldrop` starts the TUI by default. Panes:

- **Peers** — devices whose mDNS announcement was seen in the last 30 seconds.
- **Pending** — offers awaiting a decision, each tagged `known` / `NEW` / `!! CHANGED`.
- **Receiving** — active downloads with progress bar + current item.
- **Sending** — active uploads with progress bar.
- **History** — last 200 transfers (direction, status, path).

Below the panes: a scrollable Log. At the bottom: status bar (short
device fingerprint + key hints).

```sh
./ldrop           # TUI (default)
./ldrop -repl     # classic REPL
```

TUI keys:

| Key                    | Action                                                    |
|------------------------|-----------------------------------------------------------|
| `Tab` / `Shift+Tab`    | switch focus between panes                                |
| `↑` / `↓` / `k` / `j`  | move cursor in the focused pane                           |
| `PgUp` / `PgDn`        | scroll the Log; `Home` / `End` jump to top / tail         |
| `s`                    | open the file picker                                      |
| `S`                    | type a path (or several) manually                         |
| `a` / `r`              | accept / reject the focused offer                         |
| `A` / `R`              | accept / reject all pending offers                        |
| `c`                    | cancel the focused active transfer                        |
| `f`                    | forget device (drop its fingerprint from `known_hosts`)   |
| `:`                    | free-form command: `send` / `cancel` / `accept` / `reject` / `forget` |
| `?`                    | short hint line                                           |
| `q` / `Ctrl+C`         | quit (asks for confirmation if transfers are active)      |

Inside the file picker:

| Key                    | Action                                    |
|------------------------|-------------------------------------------|
| `↑` / `↓` / `j` / `k`  | move                                      |
| `→` / `Enter` / `l`    | enter directory / select file             |
| `←` / `Backspace` / `h`| go up                                     |
| `.`                    | send the current directory as-is (folder) |
| `g`                    | jump to an arbitrary path (`~` expanded)  |
| `Esc`                  | cancel picker                             |

The receiver starts automatically in TUI mode. On new offers, an OS
notification is fired (`terminal-notifier` on macOS, `notify-send` on
Linux, PowerShell balloon on Windows); silent no-op if the platform's
helper is missing.

### REPL commands

| Command                                | Description                                    |
|----------------------------------------|------------------------------------------------|
| `start`                                | start listening for shares                     |
| `send <path> [<path> ...]`             | share files/folders as one session             |
| `pending`                              | list offers awaiting a decision                |
| `accept [<id>\|all]`                   | accept an offer                                |
| `reject [<id>\|all]`                   | reject an offer                                |
| `active`                               | list active transfers                          |
| `cancel [<id>\|all]`                   | cancel an active transfer                      |
| `peers`                                | peers seen on the LAN                          |
| `history`                              | recent transfers                               |
| `forget <device>`                      | remove a device fingerprint                    |
| `config` / `config edit` / `config set <k> <v>` | show / edit / set config              |
| `help` / `?`                           | show help                                      |

Quote paths that contain spaces:

```
send "My Docs" ./photo.jpg /tmp/big.iso
```

`id` in commands is the short form (first 8 hex). A unique prefix also works.

## Configuration

Config file location (OS-specific):

- macOS: `~/Library/Application Support/ldrop/config.json`
- Linux: `${XDG_CONFIG_HOME:-~/.config}/ldrop/config.json`
- Windows: `%AppData%/ldrop/config.json`

Fields:

```json
{
  "download_dir":       "~/Downloads/ldrop",
  "device_name":        "hostname",
  "port":               0,
  "auto_accept_known":  false,
  "strict_tofu":        false,
  "notify":             true
}
```

- `auto_accept_known` — auto-accept an offer when the sender's fingerprint
  is already in `known_hosts.json`.
- `strict_tofu` — auto-reject on `!! CHANGED` (fingerprint no longer matches).
- `notify` — fire OS notifications for new offers.

Alongside `config.json`:

- `cert.pem` / `key.pem` — stable per-device TLS identity (10-year cert).
- `known_hosts.json` — TOFU table `device_name → fingerprint`.

A leading `~` in `download_dir` is expanded to the user's home directory.

## Transfer protocol

```
Sender (S)                                     Receiver (R)
--------                                       ------------
UDP listener + http3.Server + persistent TLS
mDNS advertise: SessionSummary{sid, name, count}
                                        ─────► R sees the announcement
                                               R: POST /ack
peer.Add                            ◄─────
                                        ─────► R: GET /manifest?session_id=…
return ShareSession JSON            ─────►
                                               R: shows offer, waits for accept
                                               ── if reject → POST /done immediately
                                               ── if accept, for each item:
                                                    file → GET /download?...
return file bytes (single QUIC stream) ─►     R: writes into <name>.part
                                                    dir  → GET /archive?...
return tar+lz4 stream                  ─►     R: extracts on the fly
                                               R: verifies sha256, renames
                                                  <name>.part → <name>
                                               R: POST /done
peer.Delete                         ◄─────
WaitAll returns → graceful shutdown
```

- The mDNS payload is intentionally tiny (`session_id`, `name`, `count`);
  the full item list is fetched via HTTP.
- One QUIC stream per file — the transport handles multiplexing and
  flow-control on its own; parallel Range requests aren't needed. The
  server still handles Range for third-party clients such as `curl --http3`.
- Cancellation: the receiver tears down its per-transfer `context`
  (in-flight requests fail fast); the sender calls
  `http3.Server.Close()` to abort in-flight streams.
- `Done` is sent even on `reject` / cancel so the sender doesn't sit
  around until `SenderTimeout` (5 minutes).

## Code layout

```
main.go             CLI loop / flag parsing / mode dispatch
config/             load/save config.json
dto/                ShareSession, ShareItem, SessionSummary
service/file.go     FileService: shared sessions, WriteDirArchive/ExtractDirArchive
handler/            HTTP endpoints /ack /done /manifest /download /archive
server/http.go      http3.Server wrapper (Start / Close / ForceClose)
server/listener.go  UDP listener + TLS + 7 MiB socket buffers
server/mdns.go      mDNS announcement
client/http.go      http3.Transport, all GET/POST helpers, fingerprint capture
client/mdns.go      mDNS query loop
app/sender.go       Sender: send lifecycle, active registry, Cancel
app/receiver.go     Receiver: mDNS queue, handleTransfer, downloads
app/offer.go        OfferManager: pending + active, prefix lookup, Progress link
app/history.go      bounded ring of finished transfers (in/out, status, path)
app/peers.go        PeerTracker: recently-seen devices with TTL
app/bootstrap.go    DI container
tui/                Bubble Tea UI (panes, filepicker, log, key handling)
tui/log.go          slog.Handler routing records into the Log pane
utils/param.go      timeouts, QUIC windows, UDP buffer size
utils/tls.go        LoadOrCreateTLS: persistent ECDSA P-256 identity
utils/known_hosts.go TOFU table (JSON on disk)
utils/notify.go     OS notifications (terminal-notifier / notify-send)
utils/peer.go       active-peer counter (WaitGroup + Started channel)
utils/set.go        thread-safe string set (mDNS dedup)
utils/progress.go   progress counter, speed, ETA + Reader/Writer wraps
```

## Tests

```sh
make test         # plain go test
make test-race    # with race detector
make cover        # per-package coverage (text)
make cover-html   # HTML report at coverage.html
```

- Unit tests: `dto`, `service` (archive roundtrip + zip-slip), `utils`
  (Set, Peer, Progress, TLS, KnownHosts), `handler` (every endpoint),
  `config`, `app/offer`, `app/history`, `app/peers`, `senderName`, resume
  logic (`resumeOffset`, `seedHasher`), `Sender.HasSession`.
- Regression: `TestSender_ConcurrentSendsStayActive` catches the
  historical shared-`Peer` bug.
- Integration: `app/integration_test.go` spins up a real `http3.Server` +
  `client.HTTP` on `localhost`, transfers a 200 KiB file and a folder
  with nested content, checks the full Ack / Manifest / Download /
  Archive / Done flow.

## Dependencies

- `github.com/quic-go/quic-go` — QUIC / HTTP3
- `github.com/hashicorp/mdns` — LAN service discovery
- `github.com/pierrec/lz4/v4` — folder compression
- `github.com/charmbracelet/bubbletea` / `bubbles` / `lipgloss` — TUI
