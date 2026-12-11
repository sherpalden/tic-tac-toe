package protocol

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// TestRoundTrip encodes each message type and decodes it back, asserting the
// payload survives the trip intact.
func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		typ  Type
		data any
		// check asserts the decoded envelope matches, decoding the payload via As.
		check func(t *testing.T, env Envelope)
	}{
		{
			name:  "waiting (no payload)",
			typ:   TypeWaiting,
			data:  nil,
			check: func(t *testing.T, env Envelope) {},
		},
		{
			name: "start",
			typ:  TypeStart,
			data: Start{Symbol: SymbolX, YourTurn: true},
			check: func(t *testing.T, env Envelope) {
				var s Start
				mustAs(t, env, &s)
				if s.Symbol != SymbolX || !s.YourTurn {
					t.Errorf("Start = %+v, want {X true}", s)
				}
			},
		},
		{
			name: "state",
			typ:  TypeState,
			data: State{Board: [9]string{"X", "", "O", "", "X", "", "", "", "O"}, YourTurn: false},
			check: func(t *testing.T, env Envelope) {
				var s State
				mustAs(t, env, &s)
				want := [9]string{"X", "", "O", "", "X", "", "", "", "O"}
				if s.Board != want {
					t.Errorf("Board = %v, want %v", s.Board, want)
				}
				if s.YourTurn {
					t.Errorf("YourTurn = true, want false")
				}
			},
		},
		{
			name: "invalid",
			typ:  TypeInvalid,
			data: Invalid{Reason: "cell occupied"},
			check: func(t *testing.T, env Envelope) {
				var inv Invalid
				mustAs(t, env, &inv)
				if inv.Reason != "cell occupied" {
					t.Errorf("Reason = %q", inv.Reason)
				}
			},
		},
		{
			name: "result",
			typ:  TypeResult,
			data: Result{Outcome: OutcomeDraw, Board: [9]string{"X", "O", "X", "X", "O", "O", "O", "X", "X"}},
			check: func(t *testing.T, env Envelope) {
				var r Result
				mustAs(t, env, &r)
				if r.Outcome != OutcomeDraw {
					t.Errorf("Outcome = %q, want %q", r.Outcome, OutcomeDraw)
				}
			},
		},
		{
			name:  "opponent_left (no payload)",
			typ:   TypeOpponentLeft,
			data:  nil,
			check: func(t *testing.T, env Envelope) {},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := NewEncoder(&buf).Encode(tc.typ, tc.data); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			// Framing invariant: exactly one trailing newline, none in the middle.
			b := buf.Bytes()
			if b[len(b)-1] != '\n' {
				t.Fatalf("message not newline-terminated: %q", b)
			}
			if bytes.Count(b, []byte{'\n'}) != 1 {
				t.Fatalf("message contains embedded newline: %q", b)
			}

			env, err := NewDecoder(&buf).Decode()
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if env.Type != tc.typ {
				t.Fatalf("Type = %q, want %q", env.Type, tc.typ)
			}
			tc.check(t, env)
		})
	}
}

// TestCellZeroSurvives guards the specific bug that drove the envelope design:
// a move to cell 0 must not be dropped by JSON encoding.
func TestCellZeroSurvives(t *testing.T) {
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Encode(TypeMove, Move{Cell: 0}); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(buf.String(), `"cell":0`) {
		t.Fatalf("encoded form dropped cell 0: %s", buf.String())
	}
	env, err := NewDecoder(&buf).Decode()
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	var m Move
	mustAs(t, env, &m)
	if m.Cell != 0 {
		t.Fatalf("Cell = %d, want 0", m.Cell)
	}
}

// TestMultipleMessagesOneStream writes several messages into one buffer and
// decodes them back in order, proving the newline framing separates them.
func TestMultipleMessagesOneStream(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	for i := 0; i < 3; i++ {
		if err := enc.Encode(TypeMove, Move{Cell: i}); err != nil {
			t.Fatalf("Encode %d: %v", i, err)
		}
	}

	dec := NewDecoder(&buf)
	for i := 0; i < 3; i++ {
		env, err := dec.Decode()
		if err != nil {
			t.Fatalf("Decode %d: %v", i, err)
		}
		var m Move
		mustAs(t, env, &m)
		if m.Cell != i {
			t.Fatalf("message %d: Cell = %d, want %d", i, m.Cell, i)
		}
	}
	if _, err := dec.Decode(); !errors.Is(err, io.EOF) {
		t.Fatalf("after last message: err = %v, want io.EOF", err)
	}
}

// TestFragmentedReads simulates TCP splitting a message across packets by
// feeding the decoder one byte at a time. bufio.Scanner must reassemble it.
func TestFragmentedReads(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	_ = enc.Encode(TypeStart, Start{Symbol: SymbolO, YourTurn: true})
	_ = enc.Encode(TypeMove, Move{Cell: 7})

	dec := NewDecoder(iotest.OneByteReader(&buf))

	env1, err := dec.Decode()
	if err != nil {
		t.Fatalf("Decode 1: %v", err)
	}
	if env1.Type != TypeStart {
		t.Fatalf("message 1 Type = %q, want start", env1.Type)
	}
	var s Start
	mustAs(t, env1, &s)
	if s.Symbol != SymbolO || !s.YourTurn {
		t.Fatalf("Start = %+v", s)
	}

	env2, err := dec.Decode()
	if err != nil {
		t.Fatalf("Decode 2: %v", err)
	}
	var m Move
	mustAs(t, env2, &m)
	if m.Cell != 7 {
		t.Fatalf("Move.Cell = %d, want 7", m.Cell)
	}
}

// TestDecodeEOF: decoding an empty stream yields io.EOF, not an error.
func TestDecodeEOF(t *testing.T) {
	_, err := NewDecoder(strings.NewReader("")).Decode()
	if !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want io.EOF", err)
	}
}

// TestDecodeMalformed: a non-JSON line is reported as an error.
func TestDecodeMalformed(t *testing.T) {
	_, err := NewDecoder(strings.NewReader("not json\n")).Decode()
	if err == nil {
		t.Fatal("expected error decoding malformed line, got nil")
	}
	if errors.Is(err, io.EOF) {
		t.Fatalf("got io.EOF, want a decode error")
	}
}

func mustAs(t *testing.T, env Envelope, v any) {
	t.Helper()
	if err := env.As(v); err != nil {
		t.Fatalf("As(%T): %v", v, err)
	}
}
