// Command client is the tic-tac-toe terminal client. It connects to the server
// and lets a player make moves and see the opponent's moves.
//
// main handles only startup wiring: flags and dialing. The gameplay loop lives
// in internal/client.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"

	"github.com/sherpalden/tic-tac-toe/internal/client"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "server address to connect to")
	flag.Parse()

	conn, err := net.Dial("tcp", *addr)
	if err != nil {
		log.Fatalf("connect to %s: %v", *addr, err)
	}
	defer conn.Close()

	fmt.Printf("connected to %s\n", *addr)
	if err := client.Run(conn, os.Stdin, os.Stdout); err != nil {
		log.Fatalf("client: %v", err)
	}
}
