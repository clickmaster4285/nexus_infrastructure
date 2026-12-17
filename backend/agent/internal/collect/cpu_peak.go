package collect

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
)

// Default interval for the always-on peak probe (Step 4b). Not sent/stored.
const CPUPeakInterval = 2 * time.Second

// CPUPeak tracks the highest short-interval CPU % seen since the last TakeMax.
// Used so each 15 s stored sample can include cpu.max without storing 2 s rows.
type CPUPeak struct {
	mu   sync.Mutex
	prev *cpu.TimesStat
	max  float64
	have bool
}

func NewCPUPeak() *CPUPeak { return &CPUPeak{} }

// Run samples CPU about every CPUPeakInterval until ctx is done.
func (p *CPUPeak) Run(ctx context.Context) {
	t := time.NewTicker(CPUPeakInterval)
	defer t.Stop()
	p.tick(ctx) // prime counters
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.tick(ctx)
		}
	}
}

func (p *CPUPeak) tick(ctx context.Context) {
	ts, err := cpu.TimesWithContext(ctx, false)
	if err != nil || len(ts) == 0 {
		return
	}
	cur := ts[0]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.prev != nil {
		b0, t0 := busyTotal(*p.prev)
		b1, t1 := busyTotal(cur)
		if t1 > t0 {
			pct := clamp((b1 - b0) / (t1 - t0) * 100)
			if !p.have || pct > p.max {
				p.max = pct
				p.have = true
			}
		}
	}
	p.prev = &cur
}

// TakeMax returns the peak since the previous TakeMax and resets.
// ok is false if no probe completed yet in this window.
func (p *CPUPeak) TakeMax() (pct float64, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.have {
		return 0, false
	}
	pct, ok = p.max, true
	p.max, p.have = 0, false
	return pct, ok
}
