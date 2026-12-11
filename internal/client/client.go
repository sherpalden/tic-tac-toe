package client

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/sherpalden/tic-tac-toe/internal/protocol"
)

// state is the client's view of the game, owned solely by the loop goroutine.
type state struct {
	symbol   string
	inGame   bool
	myTurn   bool
	gameOver bool
}

// Client drives one connection's gameplay over the given streams.
type Client struct {
	enc *protocol.Encoder
	dec *protocol.Decoder
	in  io.Reader
	out io.Writer
}

// Run plays until the server closes the connection or stdin ends.
func Run(conn net.Conn, in io.Reader, out io.Writer) error {
	c := &Client{
		enc: protocol.NewEncoder(conn),
		dec: protocol.NewDecoder(conn),
		in:  in,
		out: out,
	}
	return c.loop()
}

// loop multiplexes two feeders — server messages and stdin lines — into a
// single goroutine, so all game state lives here without locks.
func (c *Client) loop() error {
	serverCh := make(chan protocol.Envelope)
	serverErr := make(chan error, 1)
	go func() {
		for {
			env, err := c.dec.Decode()
			if err != nil {
				serverErr <- err
				close(serverCh)
				return
			}
			serverCh <- env
		}
	}()

	inputCh := make(chan string)
	go func() {
		sc := bufio.NewScanner(c.in)
		for sc.Scan() {
			inputCh <- sc.Text()
		}
		close(inputCh)
	}()

	var st state
	for {
		select {
		case env, ok := <-serverCh:
			if !ok {
				if err := <-serverErr; err != nil && !errors.Is(err, io.EOF) {
					return err
				}
				fmt.Fprintln(c.out, "disconnected from server")
				return nil
			}
			if c.handleServer(env, &st) {
				return nil
			}
		case line, ok := <-inputCh:
			if !ok {
				return nil
			}
			if c.handleInput(line, &st) {
				return nil
			}
		}
	}
}

// handleServer reacts to one server message. It returns true to end the client.
func (c *Client) handleServer(env protocol.Envelope, st *state) (exit bool) {
	switch env.Type {
	case protocol.TypeWaiting:
		fmt.Fprintln(c.out, "waiting for an opponent...")

	case protocol.TypeStart:
		var s protocol.Start
		_ = env.As(&s)
		st.symbol, st.inGame, st.gameOver, st.myTurn = s.Symbol, true, false, s.YourTurn
		fmt.Fprintf(c.out, "game started — you are %s\n", s.Symbol)
		fmt.Fprint(c.out, render([9]string{}))
		c.prompt(st)

	case protocol.TypeState:
		var s protocol.State
		_ = env.As(&s)
		st.myTurn = s.YourTurn
		fmt.Fprint(c.out, render(s.Board))
		c.prompt(st)

	case protocol.TypeInvalid:
		var inv protocol.Invalid
		_ = env.As(&inv)
		fmt.Fprintf(c.out, "invalid: %s\n", inv.Reason)
		st.myTurn = true // the move was rejected, so it is still our turn
		c.prompt(st)

	case protocol.TypeResult:
		var r protocol.Result
		_ = env.As(&r)
		fmt.Fprint(c.out, render(r.Board))
		fmt.Fprintf(c.out, "game over: %s\n", outcomeText(r.Outcome))
		st.inGame, st.gameOver, st.myTurn = false, true, false
		fmt.Fprintln(c.out, "play again? type: rematch, requeue, or quit")

	case protocol.TypeOpponentLeft:
		fmt.Fprintln(c.out, "opponent left — you win by forfeit; finding a new opponent...")
		st.inGame, st.gameOver, st.myTurn = false, false, false
	}
	return false
}

// handleInput reacts to one line of stdin. It returns true to end the client.
func (c *Client) handleInput(line string, st *state) (exit bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}

	if st.gameOver {
		switch strings.ToLower(line) {
		case "rematch":
			c.send(protocol.TypeRematch, nil)
			st.gameOver = false
			fmt.Fprintln(c.out, "rematch requested...")
		case "requeue":
			c.send(protocol.TypeRequeue, nil)
			st.gameOver = false
			fmt.Fprintln(c.out, "requeuing...")
		case "quit":
			c.send(protocol.TypeQuit, nil)
			return true
		default:
			fmt.Fprintln(c.out, "type: rematch, requeue, or quit")
		}
		return false
	}

	if !st.inGame {
		fmt.Fprintln(c.out, "not in a game yet")
		return false
	}
	if !st.myTurn {
		fmt.Fprintln(c.out, "not your turn")
		return false
	}

	cell, err := parseCell(line)
	if err != nil {
		fmt.Fprintf(c.out, "%v\n", err)
		return false
	}
	c.send(protocol.TypeMove, protocol.Move{Cell: cell})
	st.myTurn = false // wait for the next state before moving again
	return false
}

// prompt tells the player whose move it is.
func (c *Client) prompt(st *state) {
	switch {
	case st.myTurn:
		fmt.Fprint(c.out, "your move (1-9): ")
	case st.inGame:
		fmt.Fprintln(c.out, "waiting for opponent's move...")
	}
}

func (c *Client) send(typ protocol.Type, data any) {
	if err := c.enc.Encode(typ, data); err != nil {
		fmt.Fprintf(c.out, "send error: %v\n", err)
	}
}
