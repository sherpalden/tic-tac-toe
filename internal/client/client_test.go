package client

import (
	"bytes"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// syncBuf is a bytes.Buffer safe for the client goroutine to write while the
// test goroutine reads.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// waitFor blocks until out contains sub, or fails after a deadline. Polling the
// output is deterministic: we only proceed once the client has produced it.
func waitFor(t *testing.T, out *syncBuf, sub string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), sub) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %q; output so far:\n%s", sub, out.String())
}

// startClient runs a client against an in-memory connection, returning the
// server-side codecs, a stdin writer, and the captured output.
func startClient(t *testing.T) (srvEnc *protocol.Encoder, srvDec *protocol.Decoder, stdin *io.PipeWriter, out *syncBuf) {
	t.Helper()
	cli, srv := net.Pipe()
	pr, pw := io.Pipe()
	out = &syncBuf{}
	go func() { _ = Run(cli, pr, out) }()
	t.Cleanup(func() {
		_ = pw.Close()
		_ = cli.Close()
		_ = srv.Close()
	})
	return protocol.NewEncoder(srv), protocol.NewDecoder(srv), pw, out
}

func TestClientWaiting(t *testing.T) {
	srvEnc, _, _, out := startClient(t)
	if err := srvEnc.Encode(protocol.TypeWaiting, nil); err != nil {
		t.Fatalf("send waiting: %v", err)
	}
	waitFor(t, out, "waiting for an opponent")
}

func TestClientPlaysMove(t *testing.T) {
	srvEnc, srvDec, stdin, out := startClient(t)

	if err := srvEnc.Encode(protocol.TypeStart, protocol.Start{Symbol: protocol.SymbolX, YourTurn: true}); err != nil {
		t.Fatalf("send start: %v", err)
	}
	waitFor(t, out, "you are X")
	waitFor(t, out, "your move")

	if _, err := stdin.Write([]byte("5\n")); err != nil {
		t.Fatalf("write stdin: %v", err)
	}

	env, err := srvDec.Decode()
	if err != nil {
		t.Fatalf("decode move: %v", err)
	}
	if env.Type != protocol.TypeMove {
		t.Fatalf("got %q, want move", env.Type)
	}
	var mv protocol.Move
	_ = env.As(&mv)
	if mv.Cell != 4 { // cell "5" -> index 4
		t.Fatalf("cell = %d, want 4", mv.Cell)
	}
}

func TestClientRejectsOutOfTurnInput(t *testing.T) {
	srvEnc, _, stdin, out := startClient(t)

	// O does not move first.
	_ = srvEnc.Encode(protocol.TypeStart, protocol.Start{Symbol: protocol.SymbolO, YourTurn: false})
	waitFor(t, out, "waiting for opponent's move")

	if _, err := stdin.Write([]byte("5\n")); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	waitFor(t, out, "not your turn")
}

func TestClientRendersResultAndPrompts(t *testing.T) {
	srvEnc, _, _, out := startClient(t)

	_ = srvEnc.Encode(protocol.TypeStart, protocol.Start{Symbol: protocol.SymbolX, YourTurn: true})
	waitFor(t, out, "you are X")

	board := [9]string{"X", "X", "X", "O", "O", "", "", "", ""}
	_ = srvEnc.Encode(protocol.TypeResult, protocol.Result{Outcome: protocol.OutcomeWin, Board: board})
	waitFor(t, out, "you win!")
	waitFor(t, out, "rematch, requeue, or quit")
}

func TestClientRematchSendsMessage(t *testing.T) {
	srvEnc, srvDec, stdin, out := startClient(t)

	_ = srvEnc.Encode(protocol.TypeResult, protocol.Result{Outcome: protocol.OutcomeLose})
	waitFor(t, out, "rematch, requeue, or quit")

	if _, err := stdin.Write([]byte("rematch\n")); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	env, err := srvDec.Decode()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Type != protocol.TypeRematch {
		t.Fatalf("got %q, want rematch", env.Type)
	}
}

func TestClientOpponentLeft(t *testing.T) {
	srvEnc, _, _, out := startClient(t)
	_ = srvEnc.Encode(protocol.TypeOpponentLeft, nil)
	waitFor(t, out, "opponent left")
}
