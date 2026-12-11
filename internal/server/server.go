// Package server implements the tic-tac-toe game server: accepting TCP
// connections, framed-message I/O, matchmaking, and game orchestration.
package server

import (
	"context"
	"log"
	"net"
	"sync"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// Server accepts connections and dispatches each to a handler, pairing waiting
// connections via the Hub.
type Server struct {
	hub   *Hub
	games sync.WaitGroup // tracks running match goroutines for graceful shutdown
}

// New returns a ready Server.
func New() *Server { return &Server{hub: newHub()} }

// Run binds a listener on addr and serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve accepts connections on ln until ctx is cancelled, then waits for
// in-flight handlers to finish. Taking a listener (rather than an address) lets
// tests bind an ephemeral port and learn its real address.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	log.Printf("listening on %s", ln.Addr())

	// Cancelling ctx closes the listener, which unblocks Accept below.
	go func() {
		<-ctx.Done()
		log.Print("shutdown signal received, closing listener")
		_ = ln.Close()
	}()

	var wg sync.WaitGroup
	for {
		raw, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break // expected: listener closed during shutdown
			}
			log.Printf("accept error: %v", err)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.handleConn(ctx, raw)
		}()
	}

	wg.Wait()      // connection handlers: closing sockets ends in-flight games
	s.games.Wait() // then wait for those game goroutines to finish
	log.Print("all connections closed, exiting")
	return nil
}

// handleConn runs one connection: it starts the write pump, offers the
// connection to matchmaking, then reads framed messages until the peer
// disconnects or the server stops.
func (s *Server) handleConn(parent context.Context, raw net.Conn) {
	remote := raw.RemoteAddr()
	log.Printf("connection open: %s", remote)

	// Per-connection context: cancelled on server shutdown or when this handler
	// returns, winding down the pump and socket.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	// Close the socket when ctx is done so a blocked Decode returns promptly.
	go func() {
		<-ctx.Done()
		_ = raw.Close()
	}()

	c := newConn(raw)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.writePump(ctx)
	}()

	// Offer to matchmaking. remove() clears the queue entry if we're still
	// waiting at disconnect.
	defer s.hub.remove(c)
	s.matchmake(c)

	err := c.readLoop(func(env protocol.Envelope) error {
		return s.route(c, env)
	})
	log.Printf("connection closing: %s (%v)", remote, err)

	// If the connection dropped mid-game, tell its match so the opponent is
	// notified and the game goroutine exits. Non-blocking: the match may have
	// already ended.
	if in := c.inboxCh(); in != nil {
		select {
		case in <- event{from: c, kind: evDisconnect}:
		default:
		}
	}

	cancel()  // stop the write pump and close the socket
	wg.Wait() // wait for the pump to exit
	log.Printf("connection closed: %s", remote)
}

// matchmake offers c to the matchmaking queue: if an opponent is waiting it
// starts a game, otherwise c waits. It detaches c from any previous match
// first.
func (s *Server) matchmake(c *Conn) {
	c.setInbox(nil)
	if p := s.hub.enqueue(c); p != nil {
		s.startGame(p)
	} else {
		c.Send(protocol.TypeWaiting, nil)
	}
}

// startGame creates the match, points both connections at its inbox, launches
// the game goroutine, and sends start (X to p.x, who moves first).
func (s *Server) startGame(p *pairing) {
	m := newMatch(s, p.x, p.o)
	p.x.setInbox(m.inbox)
	p.o.setInbox(m.inbox)
	s.games.Add(1)
	go func() {
		defer s.games.Done()
		m.run()
	}()

	p.x.Send(protocol.TypeStart, protocol.Start{Symbol: protocol.SymbolX, YourTurn: true})
	p.o.Send(protocol.TypeStart, protocol.Start{Symbol: protocol.SymbolO, YourTurn: false})
}

// route forwards a client message to its match. A connection not in a game (or
// post-game, after it has been detached) is told so.
func (s *Server) route(c *Conn, env protocol.Envelope) error {
	in := c.inboxCh()
	if in == nil {
		c.Send(protocol.TypeInvalid, protocol.Invalid{Reason: "not in a game"})
		return nil
	}

	var ev event
	switch env.Type {
	case protocol.TypeMove:
		var mv protocol.Move
		if err := env.As(&mv); err != nil {
			c.Send(protocol.TypeInvalid, protocol.Invalid{Reason: "malformed move"})
			return nil
		}
		ev = event{from: c, kind: evMove, cell: mv.Cell}
	case protocol.TypeRematch:
		ev = event{from: c, kind: evRematch}
	case protocol.TypeRequeue:
		ev = event{from: c, kind: evRequeue}
	case protocol.TypeQuit:
		ev = event{from: c, kind: evQuit}
	default:
		c.Send(protocol.TypeInvalid, protocol.Invalid{
			Reason: "unsupported message: " + string(env.Type),
		})
		return nil
	}

	select {
	case in <- ev:
	default: // match ended; drop
	}
	return nil
}
