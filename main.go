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
	"syscall"
)

func main() {
	chSignal := make(chan os.Signal, 1)
	signal.Notify(chSignal, syscall.SIGINT, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	di := app.NewDI()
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
					fmt.Println("Starting server...")
					go di.Receiver.Listen()
					fmt.Println("Server listen started.")
				case "send":
					fmt.Println("Sending...")
					path := strings.TrimSpace(strings.TrimPrefix(trimmed, command))

					if path == "" {
						continue
					}

					di.Sender.Send(ctx, dto.NewShareFileDto(path))
				}
			}
		}
	}()

	<-chSignal
	cancel()
}
