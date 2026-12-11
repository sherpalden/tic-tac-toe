package server

import "sync"

// pairing is two connections matched into a game. x plays X and moves first;
// o plays O.
type pairing struct {
	x *Conn
	o *Conn
}

// Hub holds the matchmaking queue: connections waiting for an opponent. Access
// is guarded by mu; the queue changes only on connect, pair, and disconnect, so
// a mutex is simpler than a dedicated goroutine.
type Hub struct {
	mu      sync.Mutex
	waiting []*Conn
}

func newHub() *Hub { return &Hub{} }

// enqueue offers c to matchmaking. If an opponent is already waiting, the two
// are paired and the pairing is returned (the earlier waiter is X). Otherwise c
// joins the queue and nil is returned.
func (h *Hub) enqueue(c *Conn) *pairing {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.waiting) > 0 {
		opp := h.waiting[0]
		h.waiting = h.waiting[1:]
		return &pairing{x: opp, o: c}
	}
	h.waiting = append(h.waiting, c)
	return nil
}

// remove drops c from the waiting queue if present. It is a no-op if c was
// already paired (and so no longer in the queue).
func (h *Hub) remove(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for i, w := range h.waiting {
		if w == c {
			h.waiting = append(h.waiting[:i], h.waiting[i+1:]...)
			return
		}
	}
}
