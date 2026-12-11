// Command simulator load-tests the server with many automated bot clients. Each
// bot connects, plays valid random moves on its turn, and (optionally) requeues
// to play again, then quits. It reuses internal/protocol so it speaks exactly
// the same wire format as the real client.
//
// Example:
//
//	go run ./cmd/simulator -clients 100 -games 1
package main

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// stats accumulates game-level results. Counters are incremented per client,
// then reduced to games in the summary: a decisive game produces one win (and
// one loss, which we don't separately count); a draw produces two draw-outcomes;
// a forfeited game produces one survivor.
type stats struct {
	wins, draws, forfeits, errors atomic.Int64
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "server address")
	clients := flag.Int("clients", 100, "number of concurrent bot clients (use an even number)")
	games := flag.Int("games", 1, "games each bot plays before quitting")
	flag.Parse()

	var s stats
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < *clients; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := runBot(*addr, *games, &s); err != nil {
				s.errors.Add(1)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	decisive := s.wins.Load() // one win per decisive game
	drawn := s.draws.Load() / 2
	forfeited := s.forfeits.Load()
	total := decisive + drawn + forfeited

	fmt.Printf("\nsimulated %d clients x %d game(s)  (elapsed %s)\n",
		*clients, *games, elapsed.Round(time.Millisecond))
	fmt.Printf("games played: %d\n", total)
	fmt.Printf("  decisive (had a winner): %d\n", decisive)
	fmt.Printf("  drawn:                   %d\n", drawn)
	fmt.Printf("  forfeited (disconnect):  %d\n", forfeited)
	fmt.Printf("client errors: %d\n", s.errors.Load())
}

// runBot plays `games` games to completion then quits.
func runBot(addr string, games int, s *stats) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	enc := protocol.NewEncoder(conn)
	dec := protocol.NewDecoder(conn)
	played := 0

	for {
		// A generous deadline so a bot that never gets paired (e.g. an odd
		// client count) fails instead of hanging forever.
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		env, err := dec.Decode()
		if err != nil {
			if played >= games {
				return nil // EOF after we quit is expected
			}
			return err
		}

		switch env.Type {
		case protocol.TypeStart:
			var st protocol.Start
			_ = env.As(&st)
			if st.YourTurn {
				if err := move(enc, [9]string{}); err != nil {
					return err
				}
			}

		case protocol.TypeState:
			var state protocol.State
			_ = env.As(&state)
			if state.YourTurn {
				if err := move(enc, state.Board); err != nil {
					return err
				}
			}

		case protocol.TypeResult:
			var r protocol.Result
			_ = env.As(&r)
			switch r.Outcome {
			case protocol.OutcomeWin:
				s.wins.Add(1)
			case protocol.OutcomeDraw:
				s.draws.Add(1)
			}
			// a loss is implied by the opponent's win; no separate counter.
			if done, err := s.next(enc, &played, games); done {
				return err
			}

		case protocol.TypeOpponentLeft:
			// The server has already requeued us, so don't send requeue here.
			s.forfeits.Add(1)
			played++
			if played >= games {
				return enc.Encode(protocol.TypeQuit, nil)
			}
		}
		// waiting and invalid need no action.
	}
}

// next records one finished game and either quits or requeues for another.
func (s *stats) next(enc *protocol.Encoder, played *int, games int) (done bool, err error) {
	*played++
	if *played >= games {
		return true, enc.Encode(protocol.TypeQuit, nil)
	}
	return false, enc.Encode(protocol.TypeRequeue, nil)
}

// move plays a random empty cell.
func move(enc *protocol.Encoder, board [9]string) error {
	empties := make([]int, 0, len(board))
	for i, c := range board {
		if c == "" {
			empties = append(empties, i)
		}
	}
	if len(empties) == 0 {
		return nil
	}
	cell := empties[rand.IntN(len(empties))]
	return enc.Encode(protocol.TypeMove, protocol.Move{Cell: cell})
}
