package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"ldrop/app"
	"ldrop/config"
	"ldrop/dto"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
)

func main() {
	var (
		configPath  = flag.String("config", "", "path to config file (default: OS user config dir)")
		downloadDir = flag.String("d", "", "override download dir")
		deviceName  = flag.String("n", "", "override device name")
		port        = flag.Int("p", -1, "override port (0 = random)")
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

	di := app.NewDI(ctx, cfg)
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
			fmt.Println("Starting server...")
			go di.Receiver.Listen()
			fmt.Println("Server listen started.")
		})

	case "send":
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		if rest == "" {
			fmt.Println("send: path is required")
			return
		}
		file, err := dto.NewShareFileDto(rest)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("Sending...")
		if err := di.Sender.Send(ctx, file); err != nil {
			fmt.Println(err)
		}

	case "config":
		if len(fields) == 1 {
			fmt.Println(cfg)
			return
		}
		switch fields[1] {
		case "edit":
			if err := editConfig(cfg); err != nil {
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
			fmt.Println("(изменения вступят при следующем перезапуске)")
		default:
			fmt.Println("usage: config | config edit | config set <key> <value>")
		}

	default:
		fmt.Printf("unknown command: %s (try 'help')\n", fields[0])
	}
}

func editConfig(cfg *config.Config) error {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command(editor, cfg.Path())
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func printHelp() {
	fmt.Println("commands:")
	fmt.Println("  start                        — начать слушать раздачи")
	fmt.Println("  send <path>                  — расшарить файл")
	fmt.Println("  config                       — показать текущий конфиг")
	fmt.Println("  config edit                  — открыть конфиг в $EDITOR")
	fmt.Println("  config set <key> <value>     — задать поле (download_dir | device_name | port)")
	fmt.Println("  help                         — эта справка")
	fmt.Println()
	fmt.Println("flags at start:")
	fmt.Println("  -config <path>  -d <dir>  -n <name>  -p <port>")
	fmt.Println()
}
