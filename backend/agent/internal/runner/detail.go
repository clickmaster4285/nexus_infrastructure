package runner

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
)

// detailSampler runs while the core sends SetStoreDetail.
// Own collector so 15 s / live rates never shift. Samples go to the disk
// buffer (Batch path), not LiveSample.
func (a *agent) detailSampler(ctx context.Context) {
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
	turnOff := func() {
		if !on {
			return
		}
		log.Print("store detail sampling off")
		on = false
		curInterval = 0
		stopTick()
		stopDeadline()
	}
	defer turnOff()

	arm := func(sd *agentv1.SetStoreDetail) {
		interval := time.Duration(sd.GetIntervalSeconds()) * time.Second
		if interval <= 0 {
			turnOff()
			return
		}
		ttl := time.Duration(sd.GetTtlSeconds()) * time.Second
		if !on {
			log.Printf("store detail sampling on (every %ds)", sd.GetIntervalSeconds())
			_ = a.detailCol.Sample(ctx, time.Now()) // prime rates
			on = true
		}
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
		case sd := <-a.detailCtl:
			if sd == nil || sd.GetIntervalSeconds() == 0 {
				turnOff()
				continue
			}
			arm(sd)
		case <-tickC:
			if !on {
				continue
			}
			now := time.Now()
			s := a.detailCol.Sample(ctx, now)
			a.enqueueStored(s, now)
		case <-deadC:
			turnOff()
		}
	}
}

// offerDetail pushes SetStoreDetail to the detail sampler (cap-1, newest wins).
func (a *agent) offerDetail(sd *agentv1.SetStoreDetail) {
	select {
	case a.detailCtl <- sd:
	default:
		select {
		case <-a.detailCtl:
		default:
		}
		select {
		case a.detailCtl <- sd:
		default:
		}
	}
}

// enqueueStored writes a sample to the disk buffer (or short memory queue).
func (a *agent) enqueueStored(s wire.Sample, now time.Time) {
	q := a.q.Load()
	if q != nil {
		err := pushSample(q, s)
		if err == nil {
			a.signal()
			return
		}
		a.warn(now, fmt.Errorf("buffer: could not store detail sample: %w — keeping it in memory", err))
	}
	a.mu.Lock()
	a.unbuffered = append(a.unbuffered, s)
	if over := len(a.unbuffered) - maxUnbuffered; over > 0 {
		a.unbuffered = a.unbuffered[over:]
		a.unbufBase += uint64(over)
	}
	a.mu.Unlock()
	a.signal()
}