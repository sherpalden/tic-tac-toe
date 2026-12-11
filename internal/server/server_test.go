package server

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// startTestServer binds an ephemeral port, serves in the background, and
// returns the dial address plus a cleanup that stops the server.
func startTestServer(t *testing.T) (addr string, cleanup func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = New().Serve(ctx, ln)
	}()
	return ln.Addr().String(), func() {
		cancel()
		<-done
	}
}

// dial connects and returns framed encoder/decoder over the socket.
func dial(t *testing.T, addr string) (net.Conn, *protocol.Encoder, *protocol.Decoder) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	return conn, protocol.NewEncoder(conn), protocol.NewDecoder(conn)
}

// mustDecode reads the next message and fails on error.
func mustDecode(t *testing.T, dec *protocol.Decoder) protocol.Envelope {
	t.Helper()
	env, err := dec.Decode()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return env
}

// TestLoneClientWaits: a single client is told to wait for an opponent.
func TestLoneClientWaits(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	conn, _, dec := dial(t, addr)
	defer conn.Close()

	if env := mustDecode(t, dec); env.Type != protocol.TypeWaiting {
		t.Fatalf("first message = %q, want waiting", env.Type)
	}
}

// TestMatchmakingPairsTwoClients: the first client waits, the second triggers
// start for both, with X (first waiter) to move and O second.
func TestMatchmakingPairsTwoClients(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	connA, _, decA := dial(t, addr)
	defer connA.Close()
	if env := mustDecode(t, decA); env.Type != protocol.TypeWaiting {
		t.Fatalf("A first message = %q, want waiting", env.Type)
	}

	connB, _, decB := dial(t, addr)
	defer connB.Close()

	// B is the second to arrive -> plays O, does not move first.
	envB := mustDecode(t, decB)
	if envB.Type != protocol.TypeStart {
		t.Fatalf("B first message = %q, want start", envB.Type)
	}
	var sB protocol.Start
	if err := envB.As(&sB); err != nil {
		t.Fatalf("B start payload: %v", err)
	}
	if sB.Symbol != protocol.SymbolO || sB.YourTurn {
		t.Fatalf("B start = %+v, want {O false}", sB)
	}

	// A, having waited, now receives start as X with the first move.
	envA := mustDecode(t, decA)
	if envA.Type != protocol.TypeStart {
		t.Fatalf("A second message = %q, want start", envA.Type)
	}
	var sA protocol.Start
	if err := envA.As(&sA); err != nil {
		t.Fatalf("A start payload: %v", err)
	}
	if sA.Symbol != protocol.SymbolX || !sA.YourTurn {
		t.Fatalf("A start = %+v, want {X true}", sA)
	}
}

// TestMoveBeforeGameRejected: gameplay is not wired yet, so a move is rejected.
func TestMoveBeforeGameRejected(t *testing.T) {
	addr, cleanup := startTestServer(t)
	defer cleanup()

	conn, enc, dec := dial(t, addr)
	defer conn.Close()

	if env := mustDecode(t, dec); env.Type != protocol.TypeWaiting { // waiting
		t.Fatalf("first message = %q, want waiting", env.Type)
	}
	if err := enc.Encode(protocol.TypeMove, protocol.Move{Cell: 4}); err != nil {
		t.Fatalf("send move: %v", err)
	}
	if env := mustDecode(t, dec); env.Type != protocol.TypeInvalid {
		t.Fatalf("reply = %q, want invalid", env.Type)
	}
}

// TestServerStopsCleanly: cancelling the context closes the listener and the
// Serve goroutine returns (verified by cleanup joining it), and the client's
// connection is closed.
func TestServerStopsCleanly(t *testing.T) {
	addr, cleanup := startTestServer(t)

	conn, _, dec := dial(t, addr)
	if env := mustDecode(t, dec); env.Type != protocol.TypeWaiting { // waiting
		t.Fatalf("first message = %q, want waiting", env.Type)
	}

	cleanup() // cancels ctx and waits for Serve to return

	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := dec.Decode(); err == nil {
		t.Fatal("expected the connection to be closed after shutdown")
	}
	conn.Close()
}
