// Package protocol defines the wire messages exchanged between the tic-tac-toe
// server and client and the framing used to send them over TCP.
//
// Framing is newline-delimited JSON: one JSON object per line. TCP is a byte
// stream, so the newline marks where each message ends.
//
// Every message is an Envelope{Type, Data}; the receiver switches on Type and
// decodes Data (raw JSON) into the matching payload struct via Envelope.As.
package protocol

import (
	"bufio"
	"encoding/json"
	"io"
	"sync"
)

// Type is the discriminator carried by every message.
type Type string

// Server -> client message types.
const (
	TypeWaiting      Type = "waiting"       // queued, waiting for an opponent; no payload
	TypeStart        Type = "start"         // paired, game begins; carries Start
	TypeState        Type = "state"         // board changed; carries State
	TypeInvalid      Type = "invalid"       // last move rejected; carries Invalid
	TypeResult       Type = "result"        // game over; carries Result
	TypeOpponentLeft Type = "opponent_left" // opponent disconnected; you win by forfeit; no payload
)

// Client -> server message types.
const (
	TypeMove    Type = "move"    // place a mark; carries Move
	TypeRematch Type = "rematch" // after result: play the same opponent again; no payload
	TypeRequeue Type = "requeue" // after result: find a new opponent; no payload
	TypeQuit    Type = "quit"    // leave; no payload
)

// Symbol values placed on the board.
const (
	SymbolX = "X"
	SymbolO = "O"
)

// Outcome values reported in a Result.
const (
	OutcomeWin  = "win"
	OutcomeLose = "lose"
	OutcomeDraw = "draw"
)

// Envelope is the outer frame of every message. Data holds the payload as raw
// JSON so the receiver can defer decoding until it knows the Type.
type Envelope struct {
	Type Type            `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// As decodes the envelope's payload into v (a pointer to the matching payload
// struct). It is a no-op returning nil when there is no payload.
func (e Envelope) As(v any) error {
	if len(e.Data) == 0 {
		return nil
	}
	return json.Unmarshal(e.Data, v)
}

// Payload structs. A message type with no payload (waiting, opponent_left,
// rematch, requeue, quit) has no struct here.

// Start begins a game. Symbol is the recipient's mark ("X" or "O"); YourTurn
// reports whether it is the recipient's move first.
type Start struct {
	Symbol   string `json:"symbol"`
	YourTurn bool   `json:"your_turn"`
}

// State is the board after a change. Board is row-major; each cell is "", "X"
// or "O". YourTurn reports whether it is now the recipient's move.
type State struct {
	Board    [9]string `json:"board"`
	YourTurn bool      `json:"your_turn"`
}

// Invalid reports that the recipient's last move was rejected.
type Invalid struct {
	Reason string `json:"reason"`
}

// Result ends a game. Outcome is "win", "lose" or "draw" from the recipient's
// point of view; Board is the final position.
type Result struct {
	Outcome string    `json:"outcome"`
	Board   [9]string `json:"board"`
}

// Move places a mark. Cell is a row-major index in [0,8]. No omitempty: a move
// to cell 0 must survive encoding.
type Move struct {
	Cell int `json:"cell"`
}

// Encoder writes newline-delimited JSON messages to an io.Writer. Encode is
// safe for concurrent use: the mutex keeps two messages from interleaving.
type Encoder struct {
	mu sync.Mutex
	w  io.Writer
}

// NewEncoder returns an Encoder writing to w.
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{w: w}
}

// Encode marshals an Envelope{typ, data} and writes it followed by a newline.
// data may be nil for payload-less message types.
func (e *Encoder) Encode(typ Type, data any) error {
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		raw = b
	}

	line, err := json.Marshal(Envelope{Type: typ, Data: raw})
	if err != nil {
		return err
	}
	line = append(line, '\n')

	e.mu.Lock()
	defer e.mu.Unlock()
	_, err = e.w.Write(line)
	return err
}

// Decoder reads newline-delimited JSON messages from an io.Reader. Not safe for
// concurrent use; one reader goroutine should own it.
type Decoder struct {
	sc *bufio.Scanner
}

// NewDecoder returns a Decoder reading from r. bufio.Scanner handles partial
// reads and multiple messages arriving in one chunk.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{sc: bufio.NewScanner(r)}
}

// Decode reads and returns the next message. It returns io.EOF when the stream
// ends cleanly between messages.
func (d *Decoder) Decode() (Envelope, error) {
	if !d.sc.Scan() {
		if err := d.sc.Err(); err != nil {
			return Envelope{}, err
		}
		return Envelope{}, io.EOF
	}
	var env Envelope
	if err := json.Unmarshal(d.sc.Bytes(), &env); err != nil {
		return Envelope{}, err
	}
	return env, nil
}
