package api

import "sync"

// agentHub knows which gRPC streams are open for each resource, so that a
// revoke, a delete or a re-enroll can end them at once instead of letting
// an old key keep writing until the agent reconnects.
//
// A resource can have several streams for a moment (a reconnect can overlap
// the old stream); closeResource ends all of them.
type agentHub struct {
	mu      sync.Mutex
	streams map[string]map[chan struct{}]struct{} // resource id → open streams
}

func newAgentHub() *agentHub {
	return &agentHub{streams: make(map[string]map[chan struct{}]struct{})}
}

// agentStreams is the one hub for the process, like lastTouch.
var agentStreams = newAgentHub()

// register adds a stream for resourceID. closed is closed by closeResource;
// unregister removes the stream when it ends and is safe to call twice or
// after closeResource.
func (h *agentHub) register(resourceID string) (closed <-chan struct{}, unregister func()) {
	ch := make(chan struct{})
	h.mu.Lock()
	set := h.streams[resourceID]
	if set == nil {
		set = make(map[chan struct{}]struct{})
		h.streams[resourceID] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		set := h.streams[resourceID]
		if _, ok := set[ch]; !ok {
			return // already closed by closeResource, or unregistered before
		}
		delete(set, ch)
		if len(set) == 0 {
			delete(h.streams, resourceID)
		}
	}
}

// closeResource ends every open stream of resourceID. A stream registered
// afterwards (a new key) is not affected. Each channel is closed exactly once,
// because it leaves the map in the same locked step.
func (h *agentHub) closeResource(resourceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.streams[resourceID] {
		close(ch)
	}
	delete(h.streams, resourceID)
}

// open reports how many streams are registered for resourceID (tests, logs).
func (h *agentHub) open(resourceID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams[resourceID])
}
