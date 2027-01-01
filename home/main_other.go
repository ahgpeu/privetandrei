//go:build !windows && !(darwin && cgo)

package main

// For the tests of the whole on any other system:  home DIR [new|lan]

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("home DIR [new|lan]")
	}
	h, err := openHost(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		for !h.status().Ready {
			time.Sleep(200 * time.Millisecond)
		}
		for _, a := range os.Args[2:] {
			switch a {
			case "new":
				if _, err := h.add(""); err != nil {
					log.Print(err)
				}
			case "lan":
				_ = h.setLAN(true)
			}
		}
		for _, p := range h.status().Seen {
			l, _ := h.link(p.person)
			fmt.Println("LINK", p.Name, l)
		}
		for range time.Tick(30 * time.Second) {
			for _, v := range h.status().Seen {
				log.Printf("status: %s online=%v down=%d up=%d", v.IP, v.online(), v.Down, v.Up)
			}
		}
	}()
	if err := h.run(ctx); err != nil {
		log.Fatal(err)
	}
}
