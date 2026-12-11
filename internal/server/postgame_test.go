package server

import (
	"testing"
	"time"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// send transmits a payload-less message (rematch/requeue/quit).
func (p *player) send(t *testing.T, typ protocol.Type) {
	t.Helper()
	if err := p.enc.Encode(typ, nil); err != nil {
		t.Fatalf("send %s: %v", typ, err)
	}
}

// expect reads the next message and asserts its type.
func (p *player) expect(t *testing.T, who string, want protocol.Type) protocol.Envelope {
	t.Helper()
	env := mustDecode(t, p.dec)
	if env.Type != want {
		t.Fatalf("%s: message = %q, want %q", who, env.Type, want)
	}
	return env
}

// expectClosed asserts the connection has been closed by the server.
func (p *player) expectClosed(t *testing.T, who string) {
	t.Helper()
	_ = p.conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := p.dec.Decode(); err == nil {
		t.Fatalf("%s: expected the connection to be closed", who)
	}
}

// playToXWin drives a top-row win for X, leaving both players post-game.
func playToXWin(t *testing.T, x, o *player) {
	t.Helper()
	seq := []struct {
		p    *player
		cell int
	}{{x, 0}, {o, 3}, {x, 1}, {o, 4}}
	for _, mv := range seq {
		mv.p.move(t, mv.cell)
		x.expectState(t, "x")
		o.expectState(t, "o")
	}
	x.move(t, 2)
	x.expectResult(t, "x")
	o.expectResult(t, "o")
}

// TestMutualRematchSwapsSymbols: both rematch -> a new game begins with symbols
// swapped (the former O now plays X and moves first).
func TestMutualRematchSwapsSymbols(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()
	playToXWin(t, x, o)

	x.send(t, protocol.TypeRematch)
	o.send(t, protocol.TypeRematch)

	// Former O is the new X and moves first.
	var sO protocol.Start
	_ = o.expect(t, "o", protocol.TypeStart).As(&sO)
	if sO.Symbol != protocol.SymbolX || !sO.YourTurn {
		t.Fatalf("former O start = %+v, want {X true}", sO)
	}
	var sX protocol.Start
	_ = x.expect(t, "x", protocol.TypeStart).As(&sX)
	if sX.Symbol != protocol.SymbolO || sX.YourTurn {
		t.Fatalf("former X start = %+v, want {O false}", sX)
	}
}

// TestBothRequeue: both requeue -> each returns to the matchmaking queue (and,
// with only these two connected, is re-paired into a fresh game).
func TestBothRequeue(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	defer o.conn.Close()
	playToXWin(t, x, o)

	// Requeue x and wait until it is back in the queue, so ordering is
	// deterministic (the two requeues travel on separate connections). Then
	// requeue o, which pairs with the waiting x.
	x.send(t, protocol.TypeRequeue)
	x.expect(t, "x", protocol.TypeWaiting)
	o.send(t, protocol.TypeRequeue)
	o.expect(t, "o", protocol.TypeStart)
	x.expect(t, "x", protocol.TypeStart)
}

// TestBothQuitClosesConnections: both quit -> the server closes both sockets.
func TestBothQuitClosesConnections(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	playToXWin(t, x, o)

	x.send(t, protocol.TypeQuit)
	o.send(t, protocol.TypeQuit)

	x.expectClosed(t, "x")
	o.expectClosed(t, "o")
}

// TestRematchDeclinedRequeuesHopeful: x wants a rematch but o quits -> x is
// returned to the queue (receives waiting) and o is closed.
func TestRematchDeclinedRequeuesHopeful(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	x, o := pairGame(t, addr)
	defer x.conn.Close()
	playToXWin(t, x, o)

	x.send(t, protocol.TypeRematch)
	o.send(t, protocol.TypeQuit)

	x.expect(t, "x", protocol.TypeWaiting)
	o.expectClosed(t, "o")
}

// TestRequeueFirstGetsWaitingOpponent: with a third player (P3) waiting, when
// P1 and P2 finish and both requeue, the player who requeues FIRST (P2 here) is
// paired with P3; the other returns to the queue and waits.
func TestRequeueFirstGetsWaitingOpponent(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	p1, p2 := pairGame(t, addr) // p1 = X, p2 = O
	defer p1.conn.Close()
	defer p2.conn.Close()

	// P3 joins and waits.
	c3, e3, d3 := dial(t, addr)
	defer c3.Close()
	p3 := &player{c3, e3, d3}
	if env := mustDecode(t, p3.dec); env.Type != protocol.TypeWaiting {
		t.Fatalf("p3 first message = %q, want waiting", env.Type)
	}

	playToXWin(t, p1, p2) // consumes states + result for p1 and p2

	// P2 requeues first -> should pair with the waiting P3.
	p2.send(t, protocol.TypeRequeue)
	if env := mustDecode(t, p3.dec); env.Type != protocol.TypeStart {
		t.Fatalf("p3 = %q, want start (paired with P2)", env.Type)
	}
	if env := mustDecode(t, p2.dec); env.Type != protocol.TypeStart {
		t.Fatalf("p2 = %q, want start", env.Type)
	}

	// P1 requeues next -> queue is empty -> P1 waits.
	p1.send(t, protocol.TypeRequeue)
	if env := mustDecode(t, p1.dec); env.Type != protocol.TypeWaiting {
		t.Fatalf("p1 = %q, want waiting", env.Type)
	}
}
