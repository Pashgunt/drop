package main

import (
	"bufio"
	"context"
	"fmt"
	"ldrop/app"
	"ldrop/dto"
	"os"
	"os/signal"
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
				switch cmd {
				case "start":
					fmt.Println("Starting server...")
					go di.Receiver.Listen()
					fmt.Println("Server listen started.")
				case "send":
					fmt.Println("Sending...")
					di.Sender.Send(ctx, []*dto.ShareFileDto{{
						FilePath: "./",
						FileName: "text.txt",
					}})
				}
			}
		}
	}()

	<-chSignal
	cancel()
}
