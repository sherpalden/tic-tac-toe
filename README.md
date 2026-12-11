# Networked Tic-Tac-Toe

Play classic tic-tac-toe over the network. Two Go binaries:

- **`server`** — runs as a single instance, listens for TCP connections,
  auto-pairs clients, and runs each game authoritatively.
- **`client`** — run on any number of machines; connects to the server and
  provides a simple terminal interface to make moves and see the opponent's.

Standard library only — no external dependencies.

## Requirements

Go 1.27 or newer.

## Build

```bash
go build ./...                       # compile everything
# or produce named binaries:
go build -o bin/server ./cmd/server
go build -o bin/client ./cmd/client
```

## Run

Start the server (defaults to `:8080`, i.e. all interfaces):

```bash
go run ./cmd/server                  # or: go run ./cmd/server -addr :9000
```

Start a client in another terminal (repeat for as many players as you like):

```bash
go run ./cmd/client                  # connects to 127.0.0.1:8080
go run ./cmd/client -addr HOST:PORT  # connect to a remote server
```

Clients are paired two at a time in the order they connect.

## How to play

The board cells are numbered 1–9:

```
 1 | 2 | 3
-----------
 4 | 5 | 6
-----------
 7 | 8 | 9
```

- Type the number of an empty cell on your turn and press Enter.
- The board is redrawn on every move; empty cells show their number, played
  cells show `X` or `O`.
- The server validates every move (your turn, cell in range, cell free) and
  rejects invalid ones.
- When the game ends you can type `rematch`, `requeue`, or `quit`:
  - `rematch` — play the same opponent again (both must agree; symbols swap).
  - `requeue` — go back to the queue for a new opponent.
  - `quit` — leave.

Example (the winning player's view):

```
 X | X | X
-----------
 O | O | 6
-----------
 7 | 8 | 9
game over: you win!
play again? type: rematch, requeue, or quit
```

If your opponent disconnects mid-game you win by forfeit and are returned to
matchmaking to find a new opponent.

## Simulating many clients

To exercise the server with lots of players at once, use the `simulator` tool:
it opens N connections, auto-plays valid moves, and reports aggregate results.
Start the server, then:

```bash
go run ./cmd/simulator -clients 100 -games 1    # 100 clients -> 50 games
go run ./cmd/simulator -clients 100 -games 10   # each client plays 10 games
go run ./cmd/simulator -clients 1000 -games 1   # scale test
```

Use an even `-clients` count so everyone gets paired. Example output:

```
simulated 100 clients x 1 game(s)  (elapsed 31ms)
games played: 50
  decisive (had a winner): 45
  drawn:                   5
  forfeited (disconnect):  0
client errors: 0
```

This is the practical way to simulate the "1, 2, 10, 100 instances" scenario —
far simpler than launching that many interactive terminals.

## Protocol

TCP carries **newline-delimited JSON**: one message per line. Every message is
an envelope `{"type": "...", "data": {...}}`; `data` is omitted for
payload-less types.

Server → client: `waiting`, `start`, `state`, `invalid`, `result`,
`opponent_left`.
Client → server: `move`, `rematch`, `requeue`, `quit`.

Full message shapes are in [`docs/architecture.md`](docs/architecture.md).

## Design

- **Raw TCP** with a persistent connection: the server pushes the opponent's
  moves to you, which a request/response protocol can't do without polling.
- **Server-authoritative:** the client only suggests a move; the server
  validates against its own board state.
- **Concurrency:** each connection has a read loop and a buffered write pump;
  each game runs in its own goroutine driven by an inbox channel, so the board
  is touched by exactly one goroutine and needs no locks. The client mirrors
  this — one `select` loop owns all its state.
- **Scope:** reconnection/sessions were deliberately left out so a game's
  lifetime equals its two connections' lifetime (a dropped player forfeits).

See [`docs/architecture.md`](docs/architecture.md) for the full design,
including the concurrency model and how this scales to many clients.

## Layout

```
cmd/
  server/      server binary (flags, signals; delegates to internal/server)
  client/      client binary (flags, dial; delegates to internal/client)
  simulator/   load-test tool: many automated bot clients (optional/dev)
internal/
  protocol/    wire messages + newline-JSON framing (shared by both binaries)
  game/        pure game rules: board, move validation, win/draw detection
  server/      listener, matchmaking Hub, per-game goroutines
  client/      terminal rendering, input parsing, the play loop
docs/
  architecture.md
```

## Test

```bash
go test ./...                        # all tests
go test -race ./...                  # with the race detector
go vet ./... && gofmt -l .           # lint / format check
```

Coverage: pure rules (`game`) and framing (`protocol`) have table-driven unit
tests; `server` and `client` have integration tests that drive real sockets
(matchmaking, a full game to win/draw, invalid moves, disconnect/forfeit,
rematch/requeue/quit, and graceful shutdown).
