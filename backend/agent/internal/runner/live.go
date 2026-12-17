package runner

import (
	"context"
	"log"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
)

// liveTTLOverride shortens the live sampler's TTL in tests. Zero = use the
// ttl_seconds from SetLive.
var liveTTLOverride time.Duration

// liveSampler runs while the core has asked for fast samples (SetLive).
// It uses its own collector so the 15 s stored sampler's rates never shift.
// Samples go to liveOut only — never the disk buffer.
func (a *agent) liveSampler(ctx context.Context) {
	var (
		tick        *time.Ticker
		tickC       <-chan time.Time
		deadline    *time.Timer
		deadC       <-chan time.Time
		on          bool
		curInterval time.Duration
	)
	stopTick := func() {
		if tick != nil {
			tick.Stop()
			tick, tickC = nil, nil
		}
	}
	stopDeadline := func() {
		if deadline != nil {
			deadline.Stop()
			deadline, deadC = nil, nil
		}
	}
	drainLiveOut := func() {
		for {
			select {
			case <-a.liveOut:
			default:
				return
			}
		}
	}
	turnOff := func() {
		if !on {
			return
		}
		log.Print("live sampling off")
		on = false
		curInterval = 0
		stopTick()
		stopDeadline()
		drainLiveOut() // no stale samples on the next enable / reconnect
	}
	defer turnOff()

	arm := func(sl *agentv1.SetLive) {
		interval := time.Duration(sl.GetIntervalSeconds()) * time.Second
		if interval <= 0 {
			turnOff()
			return
		}
		ttl := time.Duration(sl.GetTtlSeconds()) * time.Second
		if liveTTLOverride > 0 {
			ttl = liveTTLOverride
		}
		if !on {
			log.Printf("live sampling on (every %ds)", sl.GetIntervalSeconds())
			// First sample has no CPU/net rate — take it and throw it away.
			_ = a.liveCol.Sample(ctx, time.Now())
			on = true
		}
		// Renewals only refresh the TTL; recreating the ticker every 30 s
		// caused up to one missed 2 s beat.
		if tick == nil || interval != curInterval {
			stopTick()
			tick = time.NewTicker(interval)
			tickC = tick.C
			curInterval = interval
		}
		stopDeadline()
		deadline = time.NewTimer(ttl)
		deadC = deadline.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case sl := <-a.liveCtl:
			if sl == nil || sl.GetIntervalSeconds() == 0 {
				turnOff()
				continue
			}
			arm(sl)
		case <-tickC:
			if !on {
				continue
			}
			s := a.liveCol.Sample(ctx, time.Now())
			select {
			case a.liveOut <- s:
			default:
				// Channel full: drop this newest sample (never block, never buffer).
			}
		case <-deadC:
			turnOff()
		}
	}
}

// offerLive pushes a SetLive to the live sampler without blocking.
// A newer value replaces a pending one (cap-1 channel).
func (a *agent) offerLive(sl *agentv1.SetLive) {
	select {
	case a.liveCtl <- sl:
	default:
		select {
		case <-a.liveCtl:
		default:
		}
		select {
		case a.liveCtl <- sl:
		default:
		}
	}
}

// takeLiveNonblock drains one ready live sample, if any.
func (a *agent) takeLiveNonblock() (wire.Sample, bool) {
	select {
	case s := <-a.liveOut:
		return s, true
	default:
		return wire.Sample{}, false
	}
}
