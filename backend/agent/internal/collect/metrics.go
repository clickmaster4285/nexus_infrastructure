// Package collect gathers host metrics and inventory using gopsutil.
package collect

import (
	"context"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

// Seams for tests.
var (
	partitionsFn = disk.PartitionsWithContext
	usageFn      = disk.UsageWithContext
	netIOFn      = net.IOCountersWithContext
)

type netPrev struct{ rx, tx uint64 }

// Collector keeps the previous CPU and network counters so it can compute
// rates. It is not safe for concurrent use.
type Collector struct {
	prevCPU  *cpu.TimesStat
	prevNet  map[string]netPrev
	prevTime time.Time
}

func NewCollector() *Collector { return &Collector{} }

func realFilesystem(fstype string) bool {
	switch fstype {
	case "tmpfs", "devtmpfs", "overlay", "squashfs", "proc", "sysfs", "cgroup",
		"cgroup2", "autofs", "devpts", "mqueue", "nsfs", "tracefs", "fuse.lxcfs":
		return false
	}
	return true
}

func physicalInterface(name string) bool {
	if name == "lo" {
		return false
	}
	for _, p := range []string{"veth", "docker", "br-", "virbr", "cni", "flannel", "cali"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

func rateBps(prev, cur uint64, dt time.Duration) float64 {
	if cur < prev || dt <= 0 {
		return 0
	}
	return float64(cur-prev) * 8 / dt.Seconds()
}

func busyTotal(t cpu.TimesStat) (busy, total float64) {
	total = t.User + t.System + t.Nice + t.Idle + t.Iowait + t.Irq + t.Softirq + t.Steal
	return total - t.Idle - t.Iowait, total
}

// Sample reads all metrics. The first call only primes the CPU and network
// counters, so cpu.usage_pct and net.* are omitted from it.
// The sample time is cut to whole milliseconds (which also drops Go's
// monotonic clock reading), so the time written to the disk buffer and
// resent later is exactly the time first sent: the API spots a resend by it.
func (c *Collector) Sample(ctx context.Context, now time.Time) wire.Sample {
	s := wire.Sample{Time: now.Truncate(time.Millisecond)}
	add := func(name, dev string, v float64) {
		s.Values = append(s.Values, wire.Value{Name: name, Device: dev, Value: v})
	}

	if ts, err := cpu.TimesWithContext(ctx, false); err == nil && len(ts) > 0 {
		cur := ts[0]
		if c.prevCPU != nil {
			b0, t0 := busyTotal(*c.prevCPU)
			b1, t1 := busyTotal(cur)
			if t1 > t0 {
				pct := (b1 - b0) / (t1 - t0) * 100
				add("cpu.usage_pct", "", clamp(pct))
			}
		}
		c.prevCPU = &cur
	}

	if l, err := load.AvgWithContext(ctx); err == nil {
		add("load.1", "", l.Load1)
		add("load.5", "", l.Load5)
		add("load.15", "", l.Load15)
	}

	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		add("mem.used_pct", "", m.UsedPercent)
		add("mem.used_bytes", "", float64(m.Used))
		add("mem.total_bytes", "", float64(m.Total))
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		add("swap.used_pct", "", sw.UsedPercent)
	}

	if parts, err := partitionsFn(ctx, false); err == nil {
		seen := map[string]bool{}
		for _, p := range parts {
			if !realFilesystem(p.Fstype) || seen[p.Mountpoint] || !deviceOK(p.Mountpoint) {
				continue
			}
			seen[p.Mountpoint] = true
			u, err := usageFn(ctx, p.Mountpoint)
			if err != nil || u.Total == 0 {
				continue
			}
			add("disk.used_pct", p.Mountpoint, u.UsedPercent)
			add("disk.used_bytes", p.Mountpoint, float64(u.Used))
			add("disk.total_bytes", p.Mountpoint, float64(u.Total))
		}
	}

	if ios, err := netIOFn(ctx, true); err == nil {
		cur := make(map[string]netPrev, len(ios))
		dt := now.Sub(c.prevTime)
		for _, io := range ios {
			if !physicalInterface(io.Name) || !deviceOK(io.Name) {
				continue
			}
			cur[io.Name] = netPrev{io.BytesRecv, io.BytesSent}
			if p, ok := c.prevNet[io.Name]; ok {
				add("net.rx_bps", io.Name, rateBps(p.rx, io.BytesRecv, dt))
				add("net.tx_bps", io.Name, rateBps(p.tx, io.BytesSent, dt))
			}
		}
		c.prevNet = cur
		c.prevTime = now
	}

	if up, err := host.UptimeWithContext(ctx); err == nil {
		add("uptime.seconds", "", float64(up))
	}
	return s
}

// maxDeviceLen is the longest device name the core accepts; a longer one makes
// it reject the whole batch, so such devices are skipped.
const maxDeviceLen = 128

func deviceOK(dev string) bool { return len(dev) <= maxDeviceLen }

func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
