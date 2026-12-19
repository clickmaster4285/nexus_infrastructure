package api

import "sync"

// agentStream is one open agent gRPC Connect stream for a resource.
// closed is closed by closeResource (revoke / delete / re-enroll).
// liveChanged has capacity 1 and coalesces pokeLive signals so the Connect
// loop can re-check liveWanted without waking up on every redundant poke.
type agentStream struct {
	closed      chan struct{}
	liveChanged chan struct{}
	detailChanged chan struct{}
}

// agentHub knows which gRPC streams are open for each resource, so that a
// revoke, a delete or a re-enroll can end them at once instead of letting
// an old key keep writing until the agent reconnects.
//
// A resource can have several streams for a moment (a reconnect can overlap
// the old stream); closeResource ends all of them.
type agentHub struct {
	mu      sync.Mutex
	streams map[string]map[*agentStream]struct{} // resource id → open streams
}

func newAgentHub() *agentHub {
	return &agentHub{streams: make(map[string]map[*agentStream]struct{})}
}

// agentStreams is the one hub for the process, like lastTouch.
var agentStreams = newAgentHub()

// register adds a stream for resourceID. closed is closed by closeResource;
// liveChanged / detailChanged coalesce poke signals for SetLive / SetStoreDetail.
func (h *agentHub) register(resourceID string) (closed <-chan struct{}, liveChanged <-chan struct{}, detailChanged <-chan struct{}, unregister func()) {
	s := &agentStream{
		closed:        make(chan struct{}),
		liveChanged:   make(chan struct{}, 1),
		detailChanged: make(chan struct{}, 1),
	}
	h.mu.Lock()
	set := h.streams[resourceID]
	if set == nil {
		set = make(map[*agentStream]struct{})
		h.streams[resourceID] = set
	}
	set[s] = struct{}{}
	h.mu.Unlock()

	return s.closed, s.liveChanged, s.detailChanged, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		set := h.streams[resourceID]
		if _, ok := set[s]; !ok {
			return
		}
		delete(set, s)
		if len(set) == 0 {
			delete(h.streams, resourceID)
		}
	}
}

// pokeLive wakes every open stream of resourceID so it can send SetLive on
// or off. Non-blocking: if a signal is already pending, this is a no-op.
func (h *agentHub) pokeLive(resourceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.streams[resourceID] {
		select {
		case s.liveChanged <- struct{}{}:
		default:
		}
	}
}

// pokeDetail wakes every open stream of resourceID so it can send SetStoreDetail on or off.
func (h *agentHub) pokeDetail(resourceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.streams[resourceID] {
		select {
		case s.detailChanged <- struct{}{}:
		default:
		}
	}
}

// closeResource ends every open stream of resourceID. A stream registered
// afterwards (a new key) is not affected. Each closed channel is closed
// exactly once, because it leaves the map in the same locked step.
func (h *agentHub) closeResource(resourceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.streams[resourceID] {
		close(s.closed)
	}
	delete(h.streams, resourceID)
}

// open reports how many streams are registered for resourceID (tests, logs).
func (h *agentHub) open(resourceID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams[resourceID])
}
