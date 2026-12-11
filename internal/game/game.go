// Package game implements the rules of tic-tac-toe as pure logic: a 3x3 board,
// move validation, turn tracking, and win/draw detection. It has no knowledge
// of networking, JSON, or connections, which makes it fully unit-testable in
// isolation and reusable regardless of how moves arrive.
//
// A Game is not safe for concurrent use. In the server, each game is owned by a
// single goroutine, so the board is never touched by more than one goroutine at
// a time and no locking is needed.
package game

import "errors"

// Player identifies a mark on the board. Empty is the zero value, so a fresh
// Board is all-empty without initialization.
type Player uint8

const (
	Empty Player = iota
	X
	O
)

// String renders a player as its board symbol ("X", "O", or "" for Empty).
func (p Player) String() string {
	switch p {
	case X:
		return "X"
	case O:
		return "O"
	default:
		return ""
	}
}

// Other returns the opposing player. It returns Empty for a non-player input.
func Other(p Player) Player {
	switch p {
	case X:
		return O
	case O:
		return X
	default:
		return Empty
	}
}

// Move-validation errors. They are sentinels so callers can match them with
// errors.Is and map each to a precise, player-facing reason.
var (
	ErrOutOfRange  = errors.New("cell out of range")
	ErrNotYourTurn = errors.New("not your turn")
	ErrOccupied    = errors.New("cell already occupied")
	ErrGameOver    = errors.New("game is over")
	ErrNotAPlayer  = errors.New("mark must be X or O")
)

// lines are the eight winning triples, as row-major board indices:
// three rows, three columns, two diagonals.
var lines = [8][3]int{
	{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, // rows
	{0, 3, 6}, {1, 4, 7}, {2, 5, 8}, // columns
	{0, 4, 8}, {2, 4, 6}, // diagonals
}

// Game holds a single match's state: the board, whose turn it is, and the
// derived outcome once play ends.
type Game struct {
	board  [9]Player
	turn   Player // whose move it is while the game is in progress
	winner Player // Empty until someone wins
	over   bool   // true once there is a winner or the board is full
}

// New returns a fresh game with X to move first (classic rule).
func New() *Game {
	return &Game{turn: X}
}

// Turn reports whose move it is. Its value is only meaningful while the game is
// in progress (see Over).
func (g *Game) Turn() Player { return g.turn }

// Over reports whether the game has ended (a win or a draw).
func (g *Game) Over() bool { return g.over }

// Winner returns the winning player, or Empty if there is no winner (game still
// in progress, or a draw).
func (g *Game) Winner() Player { return g.winner }

// Draw reports whether the game ended with no winner.
func (g *Game) Draw() bool { return g.over && g.winner == Empty }

// Cells returns a snapshot of the board in wire form: each cell is "", "X" or
// "O", row-major. It is a copy, safe to hand to another layer.
func (g *Game) Cells() [9]string {
	var out [9]string
	for i, p := range g.board {
		out[i] = p.String()
	}
	return out
}

// Apply places p's mark on the given cell after validating the move against the
// current state. On success it updates the board, recomputes the outcome, and
// advances the turn. On failure it returns one of the sentinel errors and
// leaves the game unchanged.
//
// Validation order: game-over, valid mark, cell range, correct turn, cell free.
func (g *Game) Apply(cell int, p Player) error {
	if g.over {
		return ErrGameOver
	}
	if p != X && p != O {
		return ErrNotAPlayer
	}
	if cell < 0 || cell >= len(g.board) {
		return ErrOutOfRange
	}
	if p != g.turn {
		return ErrNotYourTurn
	}
	if g.board[cell] != Empty {
		return ErrOccupied
	}

	g.board[cell] = p

	if w := winnerOf(g.board); w != Empty {
		g.winner = w
		g.over = true
		return nil
	}
	if isFull(g.board) {
		g.over = true // draw: over with no winner
		return nil
	}
	g.turn = Other(p)
	return nil
}

// winnerOf returns the player occupying a full winning line, or Empty if none.
func winnerOf(b [9]Player) Player {
	for _, ln := range lines {
		a := b[ln[0]]
		if a != Empty && a == b[ln[1]] && a == b[ln[2]] {
			return a
		}
	}
	return Empty
}

// isFull reports whether every cell is occupied.
func isFull(b [9]Player) bool {
	for _, c := range b {
		if c == Empty {
			return false
		}
	}
	return true
}
