package api

import (
	"sync"
	"time"

	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	metricsv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/metrics/v1"
)

// watchEvent is one message the hub fans out to every open browser watch
// for a resource. live=false means a normal stored 15 s batch; live=true
// (Task 3) means a 2 s sample that was never written to the DB.
type watchEvent struct {
	samples []*metricsv1.MetricSample
	live    bool
}

// watcher is one browser tab's subscription. events is buffered so a slow
// tab does not stall ingest; when the buffer fills we drop that watcher
// instead of blocking (see publish).
type watcher struct {
	events   chan watchEvent
	dropped  chan struct{}
	live     bool // this watch asked for 2 s live sampling
	dropOnce sync.Once
}

func (w *watcher) markDropped() {
	w.dropOnce.Do(func() { close(w.dropped) })
}

// metricHub fans metric events out to open WatchMetrics streams.
// Same idea as agentHub, but for browsers instead of agents.
type metricHub struct {
	mu       sync.Mutex
	watchers map[string]map[*watcher]struct{} // resource id → open watches
}

func newMetricHub() *metricHub {
	return &metricHub{watchers: make(map[string]map[*watcher]struct{})}
}

// metricWatchers is the one hub for the process.
var metricWatchers = newMetricHub()

// How many events a slow watcher may lag before we drop it.
const watchBuffer = 64

// Tunables as vars so scratch tests can shorten them.
// watchHeartbeatEvery: see timings.go (WATCH_HEARTBEAT_SECONDS).
var watchSessionRecheckEvery = 60 * time.Second

func countLive(set map[*watcher]struct{}) int {
	n := 0
	for w := range set {
		if w.live {
			n++
		}
	}
	return n
}

// pokeIfLiveEdge rings the agent doorbell only on 0→1 or 1→0 live watchers.
// Must be called after releasing h.mu (never poke while holding the metric lock).
func pokeIfLiveEdge(resourceID string, before, after int) {
	if (before == 0 && after == 1) || (before == 1 && after == 0) {
		agentStreams.pokeLive(resourceID)
	}
}

// subscribe registers a watcher for resourceID.
// events gets stored batches for every watcher; live samples only if live=true.
// dropped is closed if the watcher fell behind (its events are then discarded).
// cancel is safe to call twice.
func (h *metricHub) subscribe(resourceID string, live bool) (events <-chan watchEvent, dropped <-chan struct{}, cancel func()) {
	w := &watcher{
		events:  make(chan watchEvent, watchBuffer),
		dropped: make(chan struct{}),
		live:    live,
	}

	h.mu.Lock()
	set := h.watchers[resourceID]
	if set == nil {
		set = make(map[*watcher]struct{})
		h.watchers[resourceID] = set
	}
	before := countLive(set)
	set[w] = struct{}{}
	after := countLive(set)
	h.mu.Unlock()
	pokeIfLiveEdge(resourceID, before, after)

	var once sync.Once
	cancel = func() {
		once.Do(func() {
			h.mu.Lock()
			set := h.watchers[resourceID]
			if _, ok := set[w]; !ok {
				h.mu.Unlock()
				return // already dropped or cancelled
			}
			before := countLive(set)
			delete(set, w)
			if len(set) == 0 {
				delete(h.watchers, resourceID)
			}
			after := countLive(set)
			h.mu.Unlock()
			pokeIfLiveEdge(resourceID, before, after)
		})
	}
	return w.events, w.dropped, cancel
}

// publish sends ev to watchers of resourceID. Live samples go only to
// watchers that asked for live (1h); stored batches go to everyone.
// It never blocks: a watcher whose buffer is full is removed and its
// dropped channel closed, so a stalled browser cannot slow ingest.
func (h *metricHub) publish(resourceID string, ev watchEvent) {
	h.mu.Lock()
	set := h.watchers[resourceID]
	if len(set) == 0 {
		h.mu.Unlock()
		return
	}

	before := countLive(set)
	var slow []*watcher
	for w := range set {
		if ev.live && !w.live {
			continue // 24h/7d/30d tabs don't get 2 s live samples
		}
		select {
		case w.events <- ev:
		default:
			slow = append(slow, w)
		}
	}
	for _, w := range slow {
		delete(set, w)
		w.markDropped()
	}
	if len(set) == 0 {
		delete(h.watchers, resourceID)
	}
	after := countLive(set)
	h.mu.Unlock()
	pokeIfLiveEdge(resourceID, before, after)
}

// liveWanted is true when at least one open watch asked for live sampling.
// Task 3 uses this to decide whether to send SetLive to the agent.
func (h *metricHub) liveWanted(resourceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return countLive(h.watchers[resourceID]) > 0
}

// toWatchSamples maps agent samples onto the browser wire types.
func toWatchSamples(samples []*agentv1.Sample) []*metricsv1.MetricSample {
	out := make([]*metricsv1.MetricSample, 0, len(samples))
	for _, s := range samples {
		if s == nil {
			continue
		}
		vals := s.GetValues()
		mv := make([]*metricsv1.MetricValue, 0, len(vals))
		for _, v := range vals {
			if v == nil {
				continue
			}
			mv = append(mv, &metricsv1.MetricValue{
				Name:   v.GetName(),
				Device: v.GetDevice(),
				Value:  v.GetValue(),
			})
		}
		out = append(out, &metricsv1.MetricSample{
			TimeMs: s.GetTimeMs(),
			Values: mv,
		})
	}
	return out
}

// metricSamplesToWatch maps already-filtered metricSample rows to browser wire types.
func metricSamplesToWatch(samples []metricSample) []*metricsv1.MetricSample {
	out := make([]*metricsv1.MetricSample, 0, len(samples))
	for _, s := range samples {
		mv := make([]*metricsv1.MetricValue, 0, len(s.Values))
		for _, v := range s.Values {
			mv = append(mv, &metricsv1.MetricValue{
				Name:   v.Name,
				Device: v.Device,
				Value:  v.Value,
			})
		}
		out = append(out, &metricsv1.MetricSample{
			TimeMs: s.Time.UnixMilli(),
			Values: mv,
		})
	}
	return out
}
