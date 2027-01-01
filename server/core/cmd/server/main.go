package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/cacggghp/vk-turn-proxy/server/core/server"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signalChan := make(chan os.Signal, 1)
	signal.Notify(signalChan, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-signalChan
		log.Printf("Terminating...\n")
		cancel()
		<-signalChan
		log.Fatalf("Exit...\n")
	}()
	server.Run(ctx, nil, os.Args[1:])
}
