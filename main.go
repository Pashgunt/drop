package main

import (
	"bufio"
	"context"
	"fmt"
	"ldrop/app"
	"ldrop/dto"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
)

func main() {
	chSignal := make(chan os.Signal, 1)
	signal.Notify(chSignal, syscall.SIGINT, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	di := app.NewDI(ctx)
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

	var startOnce sync.Once

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case cmd := <-commandChan:
				trimmed := strings.TrimSpace(cmd)

				if trimmed == "" {
					continue
				}

				fields := strings.Fields(trimmed)
				command := fields[0]

				switch command {
				case "start":
					startOnce.Do(func() {
						fmt.Println("Starting server...")
						go di.Receiver.Listen()
						fmt.Println("Server listen started.")
					})
				case "send":
					path := strings.TrimSpace(strings.TrimPrefix(trimmed, command))

					if path == "" {
						fmt.Println("send: path is required")
						continue
					}

					file, err := dto.NewShareFileDto(path)
					if err != nil {
						fmt.Println(err)
						continue
					}

					fmt.Println("Sending...")
					if err := di.Sender.Send(ctx, file); err != nil {
						fmt.Println(err)
					}
				}
			}
		}
	}()

	<-chSignal
	cancel()
}
