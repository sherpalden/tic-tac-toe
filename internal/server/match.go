package server

import (
	"github.com/sherpalden/tic-tac-toe/internal/game"
	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// eventKind tags the inputs a match's goroutine reacts to.
type eventKind int

const (
	evMove eventKind = iota
	evDisconnect
	evRematch
	evRequeue
	evQuit
)

// event is one input to a match, sent by a player's connection goroutine.
type event struct {
	from *Conn
	kind eventKind
	cell int // for evMove
}

// match runs one game and its post-game negotiation. It owns the board and is
// the only goroutine that touches it; both players' connections feed it through
// inbox, so the game logic needs no locks. srv is used to re-matchmake players
// after the game (rematch/requeue).
type match struct {
	srv   *Server
	x, o  *Conn
	g     *game.Game
	inbox chan event
}

func newMatch(srv *Server, x, o *Conn) *match {
	return &match{srv: srv, x: x, o: o, g: game.New(), inbox: make(chan event, 8)}
}

// run plays the game, then (on a normal end) negotiates what happens next. A
// mid-game disconnect forfeits and ends the match.
func (m *match) run() {
	for ev := range m.inbox {
		switch ev.kind {
		case evMove:
			m.handleMove(ev)
			if m.g.Over() {
				m.postGame()
				return
			}
		case evDisconnect:
			// The remaining player wins by forfeit and is put back on the queue
			// for a new opponent. The dropped connection is already closing.
			rem := m.opponentOf(ev.from)
			rem.Send(protocol.TypeOpponentLeft, nil)
			ev.from.setInbox(nil)
			m.srv.matchmake(rem)
			return
		}
		// rematch/requeue/quit before the game ends are ignored.
	}
}

// handleMove validates a move and broadcasts the outcome: state to both on a
// valid move, result to both when the game ends, or invalid to the offender.
func (m *match) handleMove(ev event) {
	if err := m.g.Apply(ev.cell, m.playerOf(ev.from)); err != nil {
		ev.from.Send(protocol.TypeInvalid, protocol.Invalid{Reason: err.Error()})
		return
	}
	if m.g.Over() {
		m.broadcastResult()
		return
	}
	m.broadcastState()
}

// postGame handles each player's choice as it arrives. requeue and quit act
// immediately (so the first to requeue is matched first); rematch waits for the
// partner. A mutual rematch starts a new game with swapped symbols; a rematch
// whose partner has already left degrades to a requeue.
func (m *match) postGame() {
	wants := map[*Conn]bool{}   // players waiting for a rematch partner
	handled := map[*Conn]bool{} // players who have left this match

	// leave disposes one player: requeue puts them back on the queue, otherwise
	// the connection is closed.
	leave := func(c *Conn, requeue bool) {
		if requeue {
			m.srv.matchmake(c)
		} else {
			c.setInbox(nil)
			c.close()
		}
		handled[c] = true
	}

	for len(handled) < 2 {
		ev, ok := <-m.inbox
		if !ok {
			return
		}
		c := ev.from
		if handled[c] {
			continue // already left; ignore stray input
		}
		opp := m.opponentOf(c)

		switch ev.kind {
		case evRematch:
			switch {
			case wants[opp]:
				m.srv.startGame(&pairing{x: m.o, o: m.x}) // both agreed; swap symbols
				handled[m.x], handled[m.o] = true, true
			case handled[opp]:
				leave(c, true) // partner gone; requeue the hopeful player
			default:
				wants[c] = true // wait for the partner
			}
		case evRequeue:
			leave(c, true)
			if wants[opp] && !handled[opp] {
				leave(opp, true) // partner's rematch can no longer happen
			}
		case evQuit, evDisconnect:
			leave(c, false)
			if wants[opp] && !handled[opp] {
				leave(opp, true)
			}
		}
		// a stray move after the game is over is ignored.
	}
}

// broadcastState sends the current board to both players, each told whether it
// is now their move.
func (m *match) broadcastState() {
	board := m.g.Cells()
	turn := m.g.Turn()
	m.x.Send(protocol.TypeState, protocol.State{Board: board, YourTurn: turn == game.X})
	m.o.Send(protocol.TypeState, protocol.State{Board: board, YourTurn: turn == game.O})
}

// broadcastResult sends the final board and each player's outcome.
func (m *match) broadcastResult() {
	board := m.g.Cells()
	if m.g.Draw() {
		m.x.Send(protocol.TypeResult, protocol.Result{Outcome: protocol.OutcomeDraw, Board: board})
		m.o.Send(protocol.TypeResult, protocol.Result{Outcome: protocol.OutcomeDraw, Board: board})
		return
	}
	winner := m.g.Winner()
	m.sendResult(m.x, game.X, winner, board)
	m.sendResult(m.o, game.O, winner, board)
}

func (m *match) sendResult(c *Conn, self, winner game.Player, board [9]string) {
	outcome := protocol.OutcomeLose
	if self == winner {
		outcome = protocol.OutcomeWin
	}
	c.Send(protocol.TypeResult, protocol.Result{Outcome: outcome, Board: board})
}

func (m *match) playerOf(c *Conn) game.Player {
	if c == m.x {
		return game.X
	}
	return game.O
}

func (m *match) opponentOf(c *Conn) *Conn {
	if c == m.x {
		return m.o
	}
	return m.x
}
