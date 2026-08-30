# ldrop

Быстрая одноранговая передача файлов и папок в локальной сети. Обнаружение
через mDNS, транспорт — HTTP/3 поверх QUIC, папки жмутся LZ4 на лету.

## Возможности

- Отправка нескольких файлов и папок одной сессией.
- Папки стримятся как `tar` поверх `lz4` — без промежуточного буфера,
  память плоская даже на больших деревьях.
- Приёмник подтверждает раздачу вручную (`accept` / `reject`).
- Отмена как раздачи, так и активного приёма.
- Прогресс, скорость, ETA (для файлов — с процентом; для папок — байты
  сжатого потока).
- Транспорт: QUIC/HTTP3 с тюнингом flow-control (8 MiB / 32 MiB окна)
  и увеличенным UDP-буфером (7 MiB).
- Self-signed TLS на каждую раздачу — доверие обеспечивается mDNS-локальностью.
- Защита от zip-slip при распаковке архивов.

## Установка

```sh
make build
```

или напрямую:

```sh
go build -o ldrop .
```

Требуется Go 1.26+.

## Использование

Запуск:

```sh
./ldrop
```

Флаги CLI:

- `-config <path>` — путь к файлу конфига (по умолчанию — OS-specific dir).
- `-d <dir>` — переопределить папку загрузок на этот запуск.
- `-n <name>` — переопределить имя устройства.
- `-p <port>` — переопределить порт (`0` = свободный от ОС).
- `-repl` — использовать классический line-based REPL вместо TUI (по умолчанию TUI).

### Терминальный интерфейс

По умолчанию `./ldrop` открывает TUI. Три панели: Pending (offers ждут
решения), Receiving (активные приёмы с прогресс-баром), Sending (активные
раздачи). Ниже — лог событий, внизу — статус-строка.

```sh
./ldrop           # TUI (по умолчанию)
./ldrop -repl     # классический REPL
```

Клавиши:

| Клавиша         | Действие                                     |
|-----------------|----------------------------------------------|
| `Tab`/`Shift+Tab` | переключение фокуса между панелями         |
| `↑` / `↓` / `k` / `j` | перемещение курсора                    |
| `s`             | ввод путей для отправки (Enter, Esc — отмена) |
| `a` / `r`       | принять / отклонить выбранный offer          |
| `A` / `R`       | принять / отклонить все pending              |
| `c`             | отменить выбранную активную передачу         |
| `:`             | ввести команду (`send`, `cancel`, `accept`, `reject`) |
| `?`             | краткая справка в статус-строке              |
| `q` / `Ctrl+C`  | выход                                        |

В TUI-режиме приёмник стартует автоматически; периодические принты
прогресса заглушаются, состояние берётся из `Progress.Snapshot()`.

### Команды

| Команда                          | Описание                                              |
|----------------------------------|-------------------------------------------------------|
| `start`                          | начать слушать раздачи                                |
| `send <path> [<path> ...]`       | расшарить файлы/папки одной сессией                   |
| `pending`                        | список раздач, ждущих подтверждения                   |
| `accept [<id>\|all]`             | принять раздачу                                       |
| `reject [<id>\|all]`             | отклонить раздачу                                     |
| `active`                         | список активных передач (приём + раздача)             |
| `cancel [<id>\|all]`             | отменить активную передачу                            |
| `config`                         | показать текущий конфиг                               |
| `config edit`                    | открыть конфиг в `$EDITOR`                            |
| `config set <key> <value>`       | задать поле (`download_dir` / `device_name` / `port`) |
| `help`                           | краткая справка                                       |

Пути с пробелами берутся в двойные кавычки:

```
send "My Docs" ./photo.jpg /tmp/big.iso
```

`id` в командах — короткая форма (первые 8 hex). Уникальный префикс тоже
работает.

## Конфиг

Файл лежит в OS-specific каталоге:

- macOS: `~/Library/Application Support/ldrop/config.json`
- Linux: `${XDG_CONFIG_HOME:-~/.config}/ldrop/config.json`
- Windows: `%AppData%/ldrop/config.json`

Поля:

```json
{
  "download_dir": "~/Downloads/ldrop",
  "device_name":  "hostname",
  "port":         0
}
```

`~` в `download_dir` разворачивается в домашнюю папку.

## Протокол передачи

```
Sender (S)                                     Receiver (R)
--------                                       ------------
listener UDP + http3.Server + self-signed TLS
mDNS advertise: SessionSummary{sid, name, count}
                                        ─────► R видит анонс
                                               R: POST /ack
peer.Add                            ◄─────
                                        ─────► R: GET /manifest?session_id=…
return ShareSession JSON            ─────►
                                               R: показывает offer, ждёт accept
                                               ── если reject → сразу POST /done
                                               ── если accept, для каждого item:
                                                    file → GET /download?...
return file bytes (single QUIC stream) ─►     R: сохраняет
                                                    dir  → GET /archive?...
return tar+lz4 stream                  ─►     R: распаковывает на лету
                                               R: POST /done
peer.Delete                         ◄─────
WaitAll возвращает → сервер graceful shutdown
```

- mDNS-payload компактный (только `session_id`, `name`, `count`);
  полный список — через HTTP.
- Один QUIC-стрим на файл — мультиплексирование и flow-control делает
  сам транспорт; параллельные Range-запросы не нужны (сервер их
  поддерживает для сторонних клиентов вроде `curl --http3`).
- Отмена: приёмник рвёт `context` (in-flight запросы падают);
  отправитель делает `http3.Server.Close()`, обрывая все стримы.
- `Done` шлётся даже при `reject`/отмене, чтобы отправитель не висел
  до `SenderTimeout` (5 мин).

## Структура кода

```
main.go             CLI-цикл, парсинг команд
config/             загрузка/сохранение config.json
dto/                ShareSession, ShareItem, SessionSummary
service/file.go     FileService: shared-сессии, WriteDirArchive/ExtractDirArchive
handler/            HTTP-эндпоинты /ack /done /manifest /download /archive
server/http.go      обёртка http3.Server (Start / Close / ForceClose)
server/listener.go  UDP-listener + self-signed TLS + буферы 7 MiB
server/mdns.go      анонс в mDNS
client/http.go      клиентский http3.Transport, все GET/POST-обёртки
client/mdns.go      клиентский mDNS-опрос
app/sender.go       Sender: lifecycle раздачи, реестр активных, Cancel
app/receiver.go     Receiver: mDNS-очередь, handleTransfer, скачивание
app/offer.go        OfferManager: pending + active, поиск по префиксу
app/bootstrap.go    DI-контейнер
utils/param.go      таймауты, окна QUIC, размер UDP-буфера
utils/tls.go        генерация self-signed cert (ECDSA P-256, 24 ч)
utils/peer.go       счётчик активных пиров с WaitGroup + Started-канал
utils/set.go        потокобезопасный set строк (дедуп mDNS)
utils/progress.go   прогресс, скорость, ETA + Reader-обёртка
```

## Тесты

```sh
make test         # обычный go test
make test-race    # с race detector
make cover        # с покрытием по пакетам
```

- Юниты: `dto`, `service` (archive roundtrip + zip-slip), `utils`
  (Set, Peer, Progress, TLS), `handler` (все эндпоинты), `config`,
  `app/offer`, `senderName`.
- Интеграционник (`app/integration_test.go`): реальный `http3.Server` +
  `client.HTTP` на localhost, передача 200 KiB файла и папки с
  вложенностью, проверка Ack/Manifest/Download/Archive/Done.

Покрытие: `dto` 89%, `service` 68%, `handler` 66%, `config` 66%,
`utils` 61%, `app` 28% (интеграционник даёт cross-package 35% по коду).

## Зависимости

- `github.com/quic-go/quic-go` — QUIC/HTTP3
- `github.com/hashicorp/mdns` — обнаружение в LAN
- `github.com/pierrec/lz4/v4` — компрессия папок
- `golang.org/x/sync` (indirect)
