// Package client implements the tic-tac-toe terminal client: it dials the
// server, renders the board, reads moves from stdin, and drives the post-game
// rematch/requeue/quit prompt.
package client

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// render returns the board as a 3x3 grid. Empty cells show their 1-9 number so
// the player knows what to type; occupied cells show X or O.
func render(b [9]string) string {
	cell := func(i int) string {
		if b[i] == "" {
			return strconv.Itoa(i + 1)
		}
		return b[i]
	}
	var sb strings.Builder
	for row := 0; row < 3; row++ {
		i := row * 3
		fmt.Fprintf(&sb, " %s | %s | %s\n", cell(i), cell(i+1), cell(i+2))
		if row < 2 {
			sb.WriteString("-----------\n")
		}
	}
	return sb.String()
}

// parseCell converts player input ("1".."9") to a board index (0..8).
func parseCell(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 9 {
		return 0, fmt.Errorf("enter a cell number from 1 to 9")
	}
	return n - 1, nil
}

// outcomeText renders a result outcome as a player-facing line.
func outcomeText(outcome string) string {
	switch outcome {
	case protocol.OutcomeWin:
		return "you win!"
	case protocol.OutcomeLose:
		return "you lose."
	case protocol.OutcomeDraw:
		return "it's a draw."
	default:
		return outcome
	}
}
