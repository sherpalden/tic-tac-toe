# CLAUDE.md

Guidance for AI agents (and humans) working in this repository. Keep this file
lean and high-signal — it is loaded into context every session. Detailed design
lives in [`docs/architecture.md`](docs/architecture.md).

## What this is

Networked **tic-tac-toe** over raw TCP, written in Go. Two binaries:

- **`server`** — single instance. Listens for TCP connections, auto-pairs
  clients into games, and runs each game authoritatively.
- **`client`** — runs in 1–100 instances. Connects to the server and provides a
  primitive terminal interface to make moves and see the opponent's moves.

This is a take-home task for a senior Go backend role. Budget: ~4–6 hours of
implementation. Correctness, clarity, and idiomatic Go matter more than features.

## Status

**Implemented.** Both binaries are complete and tested (unit + socket-level
integration, race-clean). See `docs/architecture.md` for the design.

## Repository layout

```
cmd/
  server/main.go     # binary 1: listen, pair, run games
  client/main.go     # binary 2: connect, render board, send moves
  simulator/main.go  # dev tool: many automated bot clients (load test)
internal/
  protocol/          # shared wire message types + framing (encode/decode)
  game/              # pure game logic: board, moves, win/draw detection
  server/            # listener, matchmaking Hub, per-game goroutines
  client/            # terminal rendering, input parsing, the play loop
docs/
  architecture.md    # full design: protocol, concurrency, scaling
go.mod
```

## Commands (target)

```bash
go build ./...                       # build both binaries
go test ./...                        # run unit tests
go run ./cmd/server                  # start server (default :8080)
go run ./cmd/client -addr :8080      # start a client
go vet ./... && gofmt -l .           # lint / format check
```

## Non-negotiable invariants

These are the rules that keep the design correct. Do not violate them without
updating the architecture doc first.

1. **Standard library only.** No external dependencies. Networking is `net`,
   framing is `bufio` + `encoding/json`.
2. **Server is authoritative.** The client only *suggests* a move. The server
   validates every move against its own board state (cell in range, cell empty,
   it is that player's turn). Never trust client-supplied state.
3. **TCP is a byte stream, not a message stream.** Framing is our job. The wire
   format is **newline-delimited JSON** — one JSON object per line.
4. **Shared contract.** Both binaries import `internal/protocol`; the message
   structs live in exactly one place so client and server cannot drift.
5. **Game logic is pure.** `internal/game` has no networking and no I/O, so it
   is fully unit-testable in isolation.
6. **Share state by communicating.** Each game runs in its own goroutine driven
   by an inbox channel and fed by both players' connections; the board is never
   touched by more than one goroutine, so no locks. A player disconnecting ends
   the game — the opponent wins by forfeit and is requeued. There is no
   reconnection.

## Architecture at a glance

```
         ┌──────── Hub ────────┐
         │  queue []*conn      │   matchmaking FIFO (waiting connections)
         └─────────┬───────────┘
                   │ pair two waiting connections
             ┌─────┴─────┐
             │   Game    │   own goroutine + inbox chan; lock-free board
             └───────────┘   fed by both players' read loops
```

Full flows (matchmaking, rematch/requeue, scaling to millions) are in
`docs/architecture.md`.

## Scope decisions (agreed)

- **Matchmaking:** auto-pair FIFO queue (no room codes).
- **Disconnect:** opponent wins by forfeit and is requeued; no reconnection.
- **End of game:** offer rematch / requeue / quit.
- **Tests:** table-driven unit tests on `internal/game`.

## Conventions

- Format with `gofmt`; keep `go vet` clean.
- Errors wrapped with `%w`; context passed for cancellation/shutdown.
- Small, pure functions in `game`; I/O isolated at the edges (`cmd/`).
- Match the surrounding code's naming and comment density.
