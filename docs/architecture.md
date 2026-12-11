# Architecture

Networked tic-tac-toe over raw TCP, in Go. This document is the design of
record. `CLAUDE.md` is the quick reference; this is the detail behind it.

## 1. Goals and constraints

- Two binaries: a single-instance **server** and a **client** run in 1–100
  instances.
- Primitive terminal interface on the client; aesthetics are explicitly not
  evaluated.
- Idiomatic, correct, readable Go. Standard library only.
- Scoped to ~4–6 hours. We favour a clean, well-tested core over feature sprawl.

## 2. Transport: raw TCP

We use **raw TCP** (`net.Listen("tcp", ...)`), not HTTP/WebSocket/gRPC.

**Why a persistent connection at all.** When your opponent moves, the server
must *push* that move to you — the server initiates. A request/response protocol
(plain HTTP) cannot push; it forces polling or long-polling (a persistent
connection in disguise). A turn-based game is a push problem, so a persistent
connection is the right primitive.

**Why raw TCP over WebSocket.** We ship a native client binary, so we have no
browser or HTTP-proxy traversal requirements. Raw TCP is the lowest-overhead,
most transparent option and lets us demonstrate the fundamentals — framing,
connection lifecycle, the push model — without hiding them behind a library.
WebSocket would be the pragmatic choice *if* browser clients were in scope; the
protocol below ports to it almost unchanged.

**Why not UDP.** A move must never be lost or reordered. TCP's reliability and
ordering are exactly what a turn-based game wants. UDP is for fast-paced games
(e.g. FPS) that prefer dropping stale packets over waiting for a retransmit.

## 3. Wire protocol

TCP is a **byte stream, not a message stream**, so framing is our
responsibility. We use **newline-delimited JSON**: each message is one JSON
object on its own line, terminated by `\n`. Readers use `bufio.Scanner`, which
buffers until it sees the delimiter — correctly handling partial reads and
multiple messages arriving in one packet.

Every message carries a `type` discriminator. Both binaries import these structs
from `internal/protocol`, so the contract cannot drift.

### Server → Client

| type            | meaning                                   | key fields                         |
|-----------------|-------------------------------------------|------------------------------------|
| `waiting`       | queued, waiting for an opponent           | —                                  |
| `start`         | paired; game begins                       | `symbol` (X/O), `your_turn` (bool) |
| `state`         | board changed                             | `board` ([9]string), `your_turn`   |
| `invalid`       | last move rejected                        | `reason`                           |
| `result`        | game over                                 | `outcome` (win/lose/draw), `board` |
| `opponent_left` | opponent disconnected; you win by forfeit | —                                  |

### Client → Server

| type      | meaning                               | key fields           |
|-----------|---------------------------------------|----------------------|
| `move`    | place a mark                          | `cell` (0–8)         |
| `rematch` | after result: play same opponent again| —                    |
| `requeue` | after result: find a new opponent     | —                    |
| `quit`    | leave                                 | —                    |

Cells are indexed `0–8` on the wire (row-major). The client UI presents `1–9`
to the human and translates.

## 4. Server architecture

### 4.1 Ownership model

A game is driven by **three kinds of goroutine**, coordinating only through
channels — no shared mutable game state, no locks on the board:

```
         ┌──────── Hub ────────┐
         │  queue []*Conn      │   matchmaking FIFO (waiting connections)
         └─────────┬───────────┘
                   │ pair two waiting connections
             ┌─────┴─────┐
             │   Game    │   own goroutine + inbox channel; owns the board
             │  inbox ch │
             └─────┬─────┘
          ┌────────┴────────┐
   conn goroutine      conn goroutine   (one read loop per player; each
   (player X)          (player O)        forwards messages to the game inbox)
```

Because the game is owned by its own goroutine and both players' connections
simply *feed* it, there is no need for a session abstraction or a game registry:
a game's lifetime is exactly the lifetime of its two connections. When either
connection drops, the game ends.

### 4.2 Goroutines and ownership

- **Connection goroutine** (one per live socket): reads lines, decodes, and
  forwards typed events to the game it belongs to. Writes go through a
  per-connection **buffered outbound channel** drained by a single write-pump
  goroutine, so a slow or dead client can never block the game goroutine and two
  goroutines can never interleave bytes on the wire.
- **Game goroutine** (one per game): owns the board and turn state. Every input
  — a move, a disconnect, a rematch request — arrives as a message on its single
  inbox channel. Because only this goroutine touches the board, the game logic
  is **lock-free and race-free**. This is the "share memory by communicating"
  idiom.
- **Hub**: owns the matchmaking queue, guarded by a `sync.Mutex`. The queue is
  mutated rarely (enqueue on connect, pop on pair, remove on disconnect), so a
  mutex is simplest.

### 4.3 Connection lifecycle

1. Client connects. The server starts its write pump and hands the connection to
   the Hub's matchmaking queue.
2. If no opponent is waiting, the server sends `waiting` and the connection sits
   in the queue. When a second connection arrives, the Hub pops the waiting one,
   the server assigns symbols (first waiter = X and moves first), spawns a game
   goroutine, and sends each player `start`.
3. Moves flow: client sends `move{cell}` → connection goroutine → game inbox.
   The game validates (in range, correct turn, cell empty). Valid → apply,
   broadcast `state` to both. Invalid → `invalid{reason}` to the offender only.
4. On win/draw the game sends `result` to both and enters an end-of-game state
   awaiting rematch/requeue/quit.

### 4.4 Disconnect (forfeit)

There is no reconnection. When a connection goroutine's read fails mid-game, it
forwards a `disconnect` event to the game inbox. The game sends the remaining
player `opponent_left` (you win by forfeit) and then **requeues** that player
for a new opponent — they are not dropped. The dropped connection is already
closing. A player waiting in the matchmaking queue who disconnects is simply
removed from the queue.

On the client, `opponent_left` is not fatal: the client resets and keeps
running, ready for the `waiting`/`start` the server sends after requeuing it.

### 4.5 Rematch / requeue

After `result`, each client sends one of `rematch`, `requeue`, or `quit`. The
match goroutine stays alive to handle these, processing each as it arrives:

- `requeue` — the connection returns to the FIFO queue **immediately**, so the
  first player to requeue is matched first (e.g. with another player already
  waiting). It does not wait for the other player to decide.
- `quit` — the connection is closed immediately.
- `rematch` — needs **both** players to agree, so it waits for the partner. If
  both choose `rematch`, a new game starts with the same two players and swapped
  symbols. If the partner instead leaves (requeue/quit/disconnect) before
  agreeing, the hopeful rematcher degrades to a `requeue`.

Because the two decisions travel on separate connections, "first to requeue" is
defined by arrival order at the match goroutine, not by client send order.

## 5. Client architecture

A small, blocking terminal program:

- Dial the server and wait for `waiting` or `start`.
- Two concurrent concerns: a **reader goroutine** that decodes server messages
  and renders them (board, prompts, results), and the **main goroutine**
  reading stdin for moves. A channel carries parsed server state to the renderer
  / input gate so we only accept input when it is the player's turn.
- Rendering is plain ASCII:

  ```
   1 | 2 | 3        X | O | 3
  -----------      -----------
   4 | 5 | 6   →    4 | X | 6
  -----------      -----------
   7 | 8 | 9        7 | 8 | O
  ```

- If the server connection drops, the client reports it and exits.
- End of game: prompt to rematch / requeue / quit and send the matching message.

## 6. Game logic (`internal/game`)

Pure, no I/O. Roughly:

- `Board [9]Cell` where `Cell` is empty/X/O.
- `Apply(cell, player) error` — validates and mutates; returns a typed error for
  out-of-range / occupied / wrong-turn.
- `Winner() (player, bool)` and `IsFull() bool` — checked after each move via the
  eight winning lines (3 rows, 3 cols, 2 diagonals).

This package is covered by table-driven unit tests: win on each line, draw,
invalid moves, and turn enforcement.

## 7. Concurrency, shutdown, and backpressure

- `context.Context` threads through the server; `SIGINT`/`SIGTERM` cancels it,
  closing the listener and signalling all game goroutines to finish and all
  connections to close.
- Per-connection outbound channels are buffered; if a client cannot keep up and
  the buffer fills, we drop messages rather than block a game. (A tic-tac-toe
  client that cannot absorb ~9 tiny messages is effectively dead.)
- No shared mutable state across goroutines except the Hub's mutex-guarded
  matchmaking queue; the board is owned by one game goroutine.

## 8. Scaling to millions (discussion)

The transport is the easy part; the architecture is the answer.

1. **Persistent connections scale *better* here, not worse.** A game is ~9 tiny
   messages over ~a minute, so connections are ~99.9% idle. Idle TCP connections
   cost memory + a file descriptor but ≈0 CPU; a tuned box holds ~1M of them
   (the C10M problem, long solved; Go's netpoller uses epoll under the hood).
   Polling millions of clients would instead generate constant request load even
   when nothing happens — strictly worse.
2. **Stateless, horizontally-scalable game servers behind an L4 load balancer.**
   Instances are interchangeable and disposable even though each holds live
   connections.
3. **Routing paired players.** Two players may land on different instances. Two
   patterns: (a) **session affinity** — a matchmaker assigns a game to one
   instance and routes both players there, keeping game state in-memory and
   local (preferred; this is how most game backends work); or (b) a **shared
   pub/sub bus** (Redis/NATS) to relay moves across instances (more flexible,
   adds a tier and latency).
4. **State is tiny and ephemeral** — keep it in memory; back it with Redis only
   if crash-tolerance or cross-instance reconnect is required.
5. **Matchmaking shards trivially** for tic-tac-toe (any two players pair).
6. **Connection tuning:** `ulimit` / file descriptors, ephemeral port range, TCP
   buffer sizes, `SO_REUSEPORT`.

One-liner: *persistent connections for low-latency push; stateless,
affinity-routed game servers for horizontal scale; a shared store only when you
need fault tolerance or cross-node relay.*

## 9. Testing

- **Unit:** table-driven tests on `internal/game` (every winning line, draw,
  out-of-range, occupied cell, wrong turn) and on `internal/protocol` (framing,
  round-trips, fragmented reads).
- **Integration:** start the server on an ephemeral port, dial clients over a
  real socket, and assert the message exchange (greeting, matchmaking, and —
  once games exist — a full game to a result).

## 10. Scope and timebox

Agreed features: auto-pair matchmaking, server-authoritative gameplay,
forfeit-on-disconnect, rematch/requeue, unit tests on game logic.

Reconnection and session identity were considered and deliberately **cut** to
fit the time budget: without them a game's lifetime equals its two connections'
lifetime, which removes the session registry, the `resume` protocol message, and
the disconnect timer. A dropped connection simply forfeits. This keeps the
concurrency model small (a game goroutine fed by two connection goroutines) and
is the right trade for a 4–6 hour task; the scaling discussion (§8) notes where
a shared store would reintroduce resumption at scale.
