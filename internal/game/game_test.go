package game

import (
	"errors"
	"testing"
)

// applySeq plays an alternating sequence of moves starting with X (X, O, X, …)
// and fails the test if any move is rejected. It is a helper for driving a game
// to a known position.
func applySeq(t *testing.T, g *Game, cells ...int) {
	t.Helper()
	p := X
	for i, c := range cells {
		if err := g.Apply(c, p); err != nil {
			t.Fatalf("move %d (cell %d, %s): unexpected error %v", i, c, p, err)
		}
		p = Other(p)
	}
}

// TestWinningLines drives X to a win on each of the eight lines and checks the
// outcome. The O moves are chosen to not interfere.
func TestWinningLines(t *testing.T) {
	cases := []struct {
		name   string
		xCells [3]int // X's three winning cells
		oCells [2]int // O's two (losing) cells, must avoid xCells and not win
	}{
		{"row top", [3]int{0, 1, 2}, [2]int{3, 4}},
		{"row middle", [3]int{3, 4, 5}, [2]int{0, 1}},
		{"row bottom", [3]int{6, 7, 8}, [2]int{0, 1}},
		{"col left", [3]int{0, 3, 6}, [2]int{1, 2}},
		{"col middle", [3]int{1, 4, 7}, [2]int{0, 2}},
		{"col right", [3]int{2, 5, 8}, [2]int{0, 1}},
		{"diag main", [3]int{0, 4, 8}, [2]int{1, 2}},
		{"diag anti", [3]int{2, 4, 6}, [2]int{0, 1}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := New()
			// Interleave: X0, O0, X1, O1, X2 -> X completes its line on move 5.
			seq := []struct {
				cell int
				p    Player
			}{
				{tc.xCells[0], X}, {tc.oCells[0], O},
				{tc.xCells[1], X}, {tc.oCells[1], O},
				{tc.xCells[2], X},
			}
			for i, m := range seq {
				if err := g.Apply(m.cell, m.p); err != nil {
					t.Fatalf("move %d (cell %d, %s): %v", i, m.cell, m.p, err)
				}
			}
			if !g.Over() {
				t.Fatalf("game not over after winning line")
			}
			if g.Winner() != X {
				t.Fatalf("Winner = %s, want X", g.Winner())
			}
			if g.Draw() {
				t.Fatalf("Draw() = true on a win")
			}
		})
	}
}

// TestDraw plays a full board with no winner and checks draw state.
func TestDraw(t *testing.T) {
	// A known drawn game:
	//  X | O | X
	//  X | O | O
	//  O | X | X
	g := New()
	seq := []struct {
		cell int
		p    Player
	}{
		{0, X}, {1, O}, {2, X},
		{4, O}, {3, X}, {5, O},
		{7, X}, {6, O}, {8, X},
	}
	for i, m := range seq {
		if err := g.Apply(m.cell, m.p); err != nil {
			t.Fatalf("move %d (cell %d, %s): %v", i, m.cell, m.p, err)
		}
	}
	if !g.Over() {
		t.Fatal("game not over after full board")
	}
	if g.Winner() != Empty {
		t.Fatalf("Winner = %s, want Empty", g.Winner())
	}
	if !g.Draw() {
		t.Fatal("Draw() = false on a full board with no winner")
	}
}

// TestValidationErrors covers each rejection path.
func TestValidationErrors(t *testing.T) {
	t.Run("out of range", func(t *testing.T) {
		g := New()
		if err := g.Apply(9, X); !errors.Is(err, ErrOutOfRange) {
			t.Fatalf("Apply(9) err = %v, want ErrOutOfRange", err)
		}
		if err := g.Apply(-1, X); !errors.Is(err, ErrOutOfRange) {
			t.Fatalf("Apply(-1) err = %v, want ErrOutOfRange", err)
		}
	})

	t.Run("not your turn", func(t *testing.T) {
		g := New() // X to move
		if err := g.Apply(0, O); !errors.Is(err, ErrNotYourTurn) {
			t.Fatalf("O moving first: err = %v, want ErrNotYourTurn", err)
		}
	})

	t.Run("occupied", func(t *testing.T) {
		g := New()
		applySeq(t, g, 0) // X takes 0; now O to move
		if err := g.Apply(0, O); !errors.Is(err, ErrOccupied) {
			t.Fatalf("O on taken cell: err = %v, want ErrOccupied", err)
		}
	})

	t.Run("not a player", func(t *testing.T) {
		g := New()
		if err := g.Apply(0, Empty); !errors.Is(err, ErrNotAPlayer) {
			t.Fatalf("Apply with Empty: err = %v, want ErrNotAPlayer", err)
		}
	})

	t.Run("game over", func(t *testing.T) {
		g := New()
		// X wins top row: X0,O3,X1,O4,X2.
		seq := []struct {
			cell int
			p    Player
		}{{0, X}, {3, O}, {1, X}, {4, O}, {2, X}}
		for _, m := range seq {
			if err := g.Apply(m.cell, m.p); err != nil {
				t.Fatalf("setup move: %v", err)
			}
		}
		if err := g.Apply(5, O); !errors.Is(err, ErrGameOver) {
			t.Fatalf("move after win: err = %v, want ErrGameOver", err)
		}
	})
}

// TestRejectedMoveLeavesStateUnchanged ensures a failed Apply does not mutate
// the board or flip the turn.
func TestRejectedMoveLeavesStateUnchanged(t *testing.T) {
	g := New()
	applySeq(t, g, 4) // X center; O to move
	before := g.Cells()

	if err := g.Apply(4, O); !errors.Is(err, ErrOccupied) {
		t.Fatalf("err = %v, want ErrOccupied", err)
	}
	if g.Turn() != O {
		t.Fatalf("turn changed on rejected move: %s", g.Turn())
	}
	if g.Cells() != before {
		t.Fatalf("board changed on rejected move: %v -> %v", before, g.Cells())
	}
}

// TestTurnAlternation checks X and O alternate across valid moves.
func TestTurnAlternation(t *testing.T) {
	g := New()
	want := []Player{X, O, X, O}
	// Non-winning cells so the game stays in progress across all four moves.
	cells := []int{0, 1, 3, 5}
	for i, c := range cells {
		if g.Turn() != want[i] {
			t.Fatalf("before move %d: turn = %s, want %s", i, g.Turn(), want[i])
		}
		if err := g.Apply(c, want[i]); err != nil {
			t.Fatalf("move %d: %v", i, err)
		}
	}
}

// TestCells checks the wire-form snapshot mapping.
func TestCells(t *testing.T) {
	g := New()
	applySeq(t, g, 0, 1) // X0, O1
	got := g.Cells()
	want := [9]string{"X", "O", "", "", "", "", "", "", ""}
	if got != want {
		t.Fatalf("Cells() = %v, want %v", got, want)
	}
}
