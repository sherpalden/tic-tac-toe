package server

import (
	"context"
	"net"
	"sync"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// outbound is one queued message awaiting the write pump.
type outbound struct {
	typ  protocol.Type
	data any
}

// Conn wraps a net.Conn with framed reading and writing. Reads happen on the
// caller's goroutine via readLoop; writes go through a buffered channel drained
// by a single writePump goroutine, so a slow client never blocks the sender and
// messages never interleave on the wire.
type Conn struct {
	raw net.Conn
	dec *protocol.Decoder
	enc *protocol.Encoder
	out chan outbound

	mu    sync.Mutex
	inbox chan<- event // the match this connection feeds; nil when not in a game
}

// setInbox points the connection at a match inbox (nil when the game ends). The
// pointer is set by one goroutine and read by this connection's read loop, so
// access is guarded.
func (c *Conn) setInbox(in chan<- event) {
	c.mu.Lock()
	c.inbox = in
	c.mu.Unlock()
}

// inboxCh returns the current match inbox, or nil if not in a game.
func (c *Conn) inboxCh() chan<- event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inbox
}

// close closes the underlying socket, which ends the connection's read loop.
func (c *Conn) close() { _ = c.raw.Close() }

func newConn(raw net.Conn) *Conn {
	return &Conn{
		raw: raw,
		dec: protocol.NewDecoder(raw),
		enc: protocol.NewEncoder(raw),
		out: make(chan outbound, 16),
	}
}

// Send queues a message for delivery; data may be nil for payload-less types.
// Safe to call from any goroutine. If the buffer is full the message is dropped
// rather than blocking the sender.
func (c *Conn) Send(typ protocol.Type, data any) {
	select {
	case c.out <- outbound{typ: typ, data: data}:
	default:
		// Buffer full: drop. A client that can't absorb tiny messages is dead.
	}
}

// writePump drains queued messages onto the wire until the context is
// cancelled or a write fails.
func (c *Conn) writePump(ctx context.Context) {
	for {
		select {
		case msg := <-c.out:
			if err := c.enc.Encode(msg.typ, msg.data); err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// readLoop decodes framed messages and passes each to handle, until the stream
// ends or handle returns an error. It returns the error that stopped the loop
// (io.EOF on a clean disconnect).
func (c *Conn) readLoop(handle func(protocol.Envelope) error) error {
	for {
		env, err := c.dec.Decode()
		if err != nil {
			return err
		}
		if err := handle(env); err != nil {
			return err
		}
	}
}
