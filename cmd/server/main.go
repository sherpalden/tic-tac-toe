// Command server is the tic-tac-toe game server. It listens for TCP
// connections, pairs clients into games, and runs each game authoritatively.
//
// main handles only startup wiring: flags, logging, signals. The server itself
// lives in internal/server.
package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"

	"github.com/sherpalden/tic-tac-toe/internal/server"
)

func main() {
	addr := flag.String("addr", ":8080", "TCP address to listen on")
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// Turn SIGINT/SIGTERM into context cancellation for a graceful shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := server.New().Run(ctx, *addr); err != nil {
		log.Fatalf("server: %v", err)
	}
}
