package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"ldrop/app"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/tui"
	"ldrop/utils"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	var (
		configPath  = flag.String("config", "", "path to config file (default: OS user config dir)")
		downloadDir = flag.String("d", "", "override download dir")
		deviceName  = flag.String("n", "", "override device name")
		port        = flag.Int("p", -1, "override port (0 = random)")
		replMode    = flag.Bool("repl", false, "use classic line-based REPL instead of TUI")
		verbose     = flag.Bool("v", false, "verbose (debug) logging")
	)
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *downloadDir != "" {
		cfg.DownloadDir = *downloadDir
	}
	if *deviceName != "" {
		cfg.DeviceName = *deviceName
	}
	if *port >= 0 {
		cfg.Port = *port
	}

	chSignal := make(chan os.Signal, 1)
	signal.Notify(chSignal, syscall.SIGINT, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}

	di := app.NewDI(ctx, cfg)

	if !*replMode {
		slog.SetDefault(slog.New(tui.NewLogHandler(tui.LogChan, level)))
		runTUI(ctx, cancel, di, cfg, chSignal)
		return
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	commandChan := make(chan string)

	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return
			case commandChan <- scanner.Text():
			}
		}
	}()

	printHelp()
	fmt.Println(cfg)

	var startOnce sync.Once

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case cmd := <-commandChan:
				handleCommand(ctx, di, cfg, &startOnce, cmd)
			}
		}
	}()

	<-chSignal
	cancel()
}

func runTUI(ctx context.Context, cancel context.CancelFunc, di *app.DI, cfg *config.Config, chSignal chan os.Signal) {
	utils.SilentMode = true

	go di.Receiver.Listen()

	model := tui.New(ctx, di, cfg)
	p := tea.NewProgram(model,
		tea.WithInput(os.Stdin),
		tea.WithAltScreen(),
	)

	go func() {
		select {
		case <-chSignal:
			p.Quit()
		case <-ctx.Done():
			p.Quit()
		}
	}()

	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tui:", err)
	}
	cancel()
}

func handleCommand(ctx context.Context, di *app.DI, cfg *config.Config, startOnce *sync.Once, cmd string) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return
	}

	fields := strings.Fields(trimmed)
	switch fields[0] {
	case "help", "?":
		printHelp()

	case "start":
		startOnce.Do(func() {
			fmt.Println("Listening for shares...")
			go di.Receiver.Listen()
		})

	case "send":
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		if rest == "" {
			fmt.Println("send: at least one path is required")
			return
		}
		paths, err := parsePaths(rest)
		if err != nil {
			fmt.Println(err)
			return
		}
		session, err := dto.NewShareSession(paths)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("Sharing %d item(s)...\n", len(session.Items))
		id, err := di.Sender.Send(ctx, session)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("Share [%s] started (cancel %s to abort)\n", id, id)

	case "pending":
		offers := di.Offers.List()
		if len(offers) == 0 {
			fmt.Println("no pending offers")
			return
		}
		for _, o := range offers {
			fmt.Printf("  [%s] from %s: %s (%d items)\n",
				o.ID, o.From, o.Session.Name, len(o.Session.Items))
		}

	case "accept":
		handleDecision(di, fields, true)

	case "reject":
		handleDecision(di, fields, false)

	case "active":
		sends := di.Sender.List()
		recvs := di.Offers.ActiveList()
		if len(sends) == 0 && len(recvs) == 0 {
			fmt.Println("no active transfers")
			return
		}
		for _, a := range sends {
			fmt.Printf("  [%s] send: %s (%d items)\n",
				a.ID, a.Session.Name, len(a.Session.Items))
		}
		for _, a := range recvs {
			fmt.Printf("  [%s] recv: %s (%d items)\n",
				a.ID, a.Session.Name, len(a.Session.Items))
		}

	case "peers":
		if di.Peers == nil {
			return
		}
		peers := di.Peers.List()
		if len(peers) == 0 {
			fmt.Println("no peers seen recently")
			return
		}
		for _, p := range peers {
			fmt.Printf("  %s %s\n", p.DeviceName, p.Host)
		}

	case "history":
		if di.History == nil {
			return
		}
		for _, e := range di.History.List() {
			fmt.Printf("  %s %s %s (%d items, %d bytes) %s\n",
				e.EndedAt.Format("15:04:05"), e.Direction, e.Name, e.Items, e.Bytes, e.Status)
		}

	case "forget":
		if len(fields) < 2 {
			fmt.Println("forget: need device name")
			return
		}
		if di.KnownHosts != nil {
			_ = di.KnownHosts.Set(fields[1], "")
			fmt.Printf("forgot %s\n", fields[1])
		}

	case "cancel":
		handleCancel(di, fields)

	case "config":
		if len(fields) == 1 {
			fmt.Println(cfg)
			return
		}
		switch fields[1] {
		case "edit":
			if err := editConfig(ctx, cfg); err != nil {
				fmt.Println(err)
			}
		case "set":
			if len(fields) < 4 {
				fmt.Println("usage: config set <key> <value>")
				return
			}
			key := fields[2]
			value := strings.Join(fields[3:], " ")
			if err := cfg.Set(key, value); err != nil {
				fmt.Println(err)
				return
			}
			if err := cfg.Save(); err != nil {
				fmt.Println(err)
				return
			}
			fmt.Println(cfg)
			fmt.Println("(changes take effect on next start)")
		default:
			fmt.Println("usage: config | config edit | config set <key> <value>")
		}

	default:
		fmt.Printf("unknown command: %s (try 'help')\n", fields[0])
	}
}

func editConfig(ctx context.Context, cfg *config.Config) error {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		if runtime.GOOS == "windows" {
			editor = "notepad"
		} else {
			editor = "vi"
		}
	}
	cmd := exec.CommandContext(ctx, editor, cfg.Path())
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func printHelp() {
	fmt.Println("commands:")
	fmt.Println("  start                                  — start listening for shares")
	fmt.Println("  send <path> [<path> ...]               — share files/folders as one session")
	fmt.Println("                                           (folders streamed as lz4; quote paths with spaces)")
	fmt.Println("  pending                                — list offers awaiting a decision")
	fmt.Println("  accept [<id>|all]                      — accept an offer")
	fmt.Println("  reject [<id>|all]                      — reject an offer")
	fmt.Println("  active                                 — active transfers (recv + send)")
	fmt.Println("  cancel [<id>|all]                      — cancel an active transfer")
	fmt.Println("  peers                                  — peers seen on the LAN")
	fmt.Println("  history                                — recent transfers")
	fmt.Println("  forget <device>                        — remove a device fingerprint")
	fmt.Println("  config                                 — show current config")
	fmt.Println("  config edit                            — open config in $EDITOR")
	fmt.Println("  config set <key> <value>               — set a field")
	fmt.Println("                                           (download_dir | device_name | port |")
	fmt.Println("                                            auto_accept_known | strict_tofu |")
	fmt.Println("                                            allowed_only | notify)")
	fmt.Println("  help                                   — this help")
	fmt.Println()
	fmt.Println("flags at start:")
	fmt.Println("  -config <path>  -d <dir>  -n <name>  -p <port>  -repl  -v")
	fmt.Println()
}

func handleDecision(di *app.DI, fields []string, accept bool) {
	verb := "accept"
	if !accept {
		verb = "reject"
	}

	offers := di.Offers.List()
	if len(offers) == 0 {
		fmt.Printf("nothing to %s\n", verb)
		return
	}

	if len(fields) < 2 {
		if len(offers) != 1 {
			fmt.Printf("specify id (%s <id> | %s all)\n", fields[0], fields[0])
			return
		}
		decideOne(offers[0], accept)
		return
	}

	if fields[1] == "all" {
		for _, o := range offers {
			decideOne(o, accept)
		}
		return
	}

	o, ok := di.Offers.Find(fields[1])
	if !ok {
		fmt.Printf("not found or ambiguous: %s\n", fields[1])
		return
	}
	decideOne(o, accept)
}

func handleCancel(di *app.DI, fields []string) {
	sends := di.Sender.List()
	recvs := di.Offers.ActiveList()
	total := len(sends) + len(recvs)
	if total == 0 {
		fmt.Println("no active transfers")
		return
	}

	if len(fields) < 2 {
		if total != 1 {
			fmt.Println("specify id (cancel <id> | cancel all)")
			return
		}
		if len(sends) == 1 {
			cancelSend(di, sends[0].ID)
		} else {
			cancelRecv(di, recvs[0].ID)
		}
		return
	}

	if fields[1] == "all" {
		for _, a := range recvs {
			cancelRecv(di, a.ID)
		}
		for _, a := range sends {
			cancelSend(di, a.ID)
		}
		return
	}

	if id, ok := di.Offers.CancelActive(fields[1]); ok {
		fmt.Printf("[%s] recv cancelled\n", id)
		return
	}
	if id, ok := di.Sender.Cancel(fields[1]); ok {
		fmt.Printf("[%s] send cancelled\n", id)
		return
	}
	fmt.Printf("not found or ambiguous: %s\n", fields[1])
}

func cancelSend(di *app.DI, id string) {
	if realID, ok := di.Sender.Cancel(id); ok {
		fmt.Printf("[%s] send cancelled\n", realID)
	}
}

func cancelRecv(di *app.DI, id string) {
	if realID, ok := di.Offers.CancelActive(id); ok {
		fmt.Printf("[%s] recv cancelled\n", realID)
	}
}

func decideOne(o *app.Offer, accept bool) {
	action := "accepted"
	if !accept {
		action = "rejected"
	}
	if !o.Decide(accept) {
		fmt.Printf("[%s] already decided\n", o.ID)
		return
	}
	fmt.Printf("[%s] %s\n", o.ID, action)
}

// parsePaths splits a user-typed list of paths. Supports:
//   - whitespace separation
//   - double-quoted "..." and single-quoted '...' tokens
//   - backslash escape outside quotes (\" \  \\ ...)
//
// Inside single quotes, nothing is interpreted (POSIX style). Inside
// double quotes, backslash escapes the next character.
func parsePaths(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	const (
		stateDefault = iota
		stateSingle
		stateDouble
	)
	state := stateDefault
	escaped := false
	hasToken := false

	flush := func() {
		if hasToken {
			out = append(out, cur.String())
			cur.Reset()
			hasToken = false
		}
	}

	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			hasToken = true
			escaped = false
			continue
		}
		switch state {
		case stateDefault:
			switch r {
			case '\\':
				escaped = true
			case '\'':
				state = stateSingle
				hasToken = true
			case '"':
				state = stateDouble
				hasToken = true
			case ' ', '\t':
				flush()
			default:
				cur.WriteRune(r)
				hasToken = true
			}
		case stateSingle:
			if r == '\'' {
				state = stateDefault
			} else {
				cur.WriteRune(r)
			}
		case stateDouble:
			switch r {
			case '\\':
				escaped = true
			case '"':
				state = stateDefault
			default:
				cur.WriteRune(r)
			}
		}
	}

	if state != stateDefault {
		return nil, fmt.Errorf("unterminated quoted path")
	}
	if escaped {
		return nil, fmt.Errorf("trailing backslash")
	}
	flush()
	if len(out) == 0 {
		return nil, fmt.Errorf("no paths provided")
	}
	return out, nil
}
