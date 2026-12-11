package client

import (
	"testing"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

func TestRenderEmpty(t *testing.T) {
	got := render([9]string{})
	want := " 1 | 2 | 3\n-----------\n 4 | 5 | 6\n-----------\n 7 | 8 | 9\n"
	if got != want {
		t.Fatalf("render empty =\n%q\nwant\n%q", got, want)
	}
}

func TestRenderMixed(t *testing.T) {
	// X | O | 3
	// 4 | X | 6
	// 7 | 8 | O
	b := [9]string{"X", "O", "", "", "X", "", "", "", "O"}
	got := render(b)
	want := " X | O | 3\n-----------\n 4 | X | 6\n-----------\n 7 | 8 | O\n"
	if got != want {
		t.Fatalf("render mixed =\n%q\nwant\n%q", got, want)
	}
}

func TestParseCell(t *testing.T) {
	ok := map[string]int{"1": 0, "5": 4, "9": 8, "  3 ": 2}
	for in, want := range ok {
		got, err := parseCell(in)
		if err != nil {
			t.Fatalf("parseCell(%q) error: %v", in, err)
		}
		if got != want {
			t.Fatalf("parseCell(%q) = %d, want %d", in, got, want)
		}
	}

	for _, in := range []string{"0", "10", "-1", "a", "", "  "} {
		if _, err := parseCell(in); err == nil {
			t.Fatalf("parseCell(%q): expected error", in)
		}
	}
}

func TestOutcomeText(t *testing.T) {
	cases := map[string]string{
		protocol.OutcomeWin:  "you win!",
		protocol.OutcomeLose: "you lose.",
		protocol.OutcomeDraw: "it's a draw.",
		"weird":              "weird",
	}
	for in, want := range cases {
		if got := outcomeText(in); got != want {
			t.Fatalf("outcomeText(%q) = %q, want %q", in, got, want)
		}
	}
}
