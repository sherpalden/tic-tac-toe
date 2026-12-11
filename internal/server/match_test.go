package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// player bundles a connection with its codecs for driving a game in tests.
type player struct {
	conn net.Conn
	enc  *protocol.Encoder
	dec  *protocol.Decoder
}

// pairGame connects two clients and consumes the matchmaking messages, leaving
// both at the start of a fresh game (x moves first).
func pairGame(t *testing.T, addr string) (x, o *player) {
	t.Helper()

	cx, ex, dx := dial(t, addr)
	if env := mustDecode(t, dx); env.Type != protocol.TypeWaiting {
		t.Fatalf("x first message = %q, want waiting", env.Type)
	}
	co, eo, do := dial(t, addr)

	if env := mustDecode(t, do); env.Type != protocol.TypeStart {
		t.Fatalf("o first message = %q, want start", env.Type)
	}
	if env := mustDecode(t, dx); env.Type != protocol.TypeStart {
		t.Fatalf("x second message = %q, want start", env.Type)
	}
	return &player{cx, ex, dx}, &player{co, eo, do}
}

// move sends a move and fails on a transport error.
func (p *player) move(t *testing.T, cell int) {
	t.Helper()
	if err := p.enc.Encode(protocol.TypeMove, protocol.Move{Cell: cell}); err != nil {
		t.Fatalf("send move %d: %v", cell, err)
	}
}

// expectState reads a state message and returns it.
func (p *player) expectState(t *testing.T, who string) protocol.State {
	t.Helper()
	env := mustDecode(t, p.dec)
	if env.Type != protocol.TypeState {
		t.Fatalf("%s: message = %q, want state", who, env.Type)
	}
	var s protocol.State
	if err := env.As(&s); err != nil {
		t.Fatalf("%s: state payload: %v", who, err)
	}
	return s
}

// expectResult reads a result message and returns it.
func (p *player) expectResult(t *testing.T, who string) protocol.Result {
	t.Helper()
	env := mustDecode(t, p.dec)
	if env.Type != protocol.TypeResult {
		t.Fatalf("%s: message = %q, want result", who, env.Type)
	}
	var r protocol.Result
	if err := env.As(&r); err != nil {
		t.Fatalf("%s: result payload: %v", who, err)
	}
	return r
}

// TestFullGameXWins drives X to a top-row win and checks both results.
func TestFullGameXWins(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()

	// Each non-terminal move produces a state for both players.
	// X0, O3, X1, O4 -> then X2 wins.
	seq := []struct {
		p    *player
		cell int
	}{{x, 0}, {o, 3}, {x, 1}, {o, 4}}
	for _, mv := range seq {
		mv.p.move(t, mv.cell)
		x.expectState(t, "x")
		o.expectState(t, "o")
	}

	x.move(t, 2) // winning move -> result to both
	rx := x.expectResult(t, "x")
	ro := o.expectResult(t, "o")
	if rx.Outcome != protocol.OutcomeWin {
		t.Fatalf("x outcome = %q, want win", rx.Outcome)
	}
	if ro.Outcome != protocol.OutcomeLose {
		t.Fatalf("o outcome = %q, want lose", ro.Outcome)
	}
	wantBoard := [9]string{"X", "X", "X", "O", "O", "", "", "", ""}
	if rx.Board != wantBoard {
		t.Fatalf("final board = %v, want %v", rx.Board, wantBoard)
	}
}

// TestDrawGame plays to a full board with no winner.
func TestDrawGame(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()

	// X | O | X
	// X | O | O
	// O | X | X   -> draw
	seq := []struct {
		p    *player
		cell int
	}{{x, 0}, {o, 1}, {x, 2}, {o, 4}, {x, 3}, {o, 5}, {x, 7}, {o, 6}}
	for _, mv := range seq {
		mv.p.move(t, mv.cell)
		x.expectState(t, "x")
		o.expectState(t, "o")
	}

	x.move(t, 8) // fills the board -> draw result to both
	if r := x.expectResult(t, "x"); r.Outcome != protocol.OutcomeDraw {
		t.Fatalf("x outcome = %q, want draw", r.Outcome)
	}
	if r := o.expectResult(t, "o"); r.Outcome != protocol.OutcomeDraw {
		t.Fatalf("o outcome = %q, want draw", r.Outcome)
	}
}

// TestOutOfTurnMoveRejected: O moving first is rejected, X sees nothing.
func TestOutOfTurnMoveRejected(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()

	o.move(t, 0) // not O's turn
	env := mustDecode(t, o.dec)
	if env.Type != protocol.TypeInvalid {
		t.Fatalf("o message = %q, want invalid", env.Type)
	}
	var inv protocol.Invalid
	_ = env.As(&inv)
	if !strings.Contains(inv.Reason, "your turn") {
		t.Fatalf("reason = %q, want it to mention turn", inv.Reason)
	}

	// The game continues normally: X can still move.
	x.move(t, 0)
	x.expectState(t, "x")
	o.expectState(t, "o")
}

// TestDisconnectForfeits: when X drops, O is told the opponent left and is then
// requeued for a new opponent (queue empty here, so O waits).
func TestDisconnectForfeits(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer o.conn.Close()

	x.conn.Close() // X disconnects

	if env := mustDecode(t, o.dec); env.Type != protocol.TypeOpponentLeft {
		t.Fatalf("o message = %q, want opponent_left", env.Type)
	}
	if env := mustDecode(t, o.dec); env.Type != protocol.TypeWaiting {
		t.Fatalf("o message = %q, want waiting (requeued)", env.Type)
	}
}

// TestGracefulShutdownMidGame: cancelling the server during a live game closes
// both players' connections and lets Serve return promptly (it waits for the
// match goroutine, so a hang here means a leaked game).
func TestGracefulShutdownMidGame(t *testing.T) {
	addr, cleanup := startTestServer(t)

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()

	x.move(t, 4) // a move in flight, so a match goroutine is active
	x.expectState(t, "x")
	o.expectState(t, "o")

	done := make(chan struct{})
	go func() { cleanup(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not complete; a game goroutine may be leaked")
	}

	x.expectClosed(t, "x")
	o.expectClosed(t, "o")
}

// TestForfeitSurvivorPairsWithWaiter: P1 and P2 are playing, P3 waits. When P1
// drops, P2 is requeued and immediately paired with P3.
func TestForfeitSurvivorPairsWithWaiter(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	p1, p2 := pairGame(t, addr)
	defer p2.conn.Close()

	c3, e3, d3 := dial(t, addr)
	defer c3.Close()
	p3 := &player{c3, e3, d3}
	if env := mustDecode(t, p3.dec); env.Type != protocol.TypeWaiting {
		t.Fatalf("p3 first = %q, want waiting", env.Type)
	}

	p1.conn.Close() // P1 drops mid-game

	if env := mustDecode(t, p2.dec); env.Type != protocol.TypeOpponentLeft {
		t.Fatalf("p2 = %q, want opponent_left", env.Type)
	}
	// P2 requeued -> paired with waiting P3.
	if env := mustDecode(t, p2.dec); env.Type != protocol.TypeStart {
		t.Fatalf("p2 = %q, want start (paired with P3)", env.Type)
	}
	if env := mustDecode(t, p3.dec); env.Type != protocol.TypeStart {
		t.Fatalf("p3 = %q, want start", env.Type)
	}
}
