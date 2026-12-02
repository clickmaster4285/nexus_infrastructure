// Package runner is the agent's collect/send loop.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"math/rand"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/buffer"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/client"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/collect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/config"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

const (
	maxBatchValues      = 5000
	bufferMaxAge        = 10 * time.Minute
	inventoryEvery      = time.Hour
	inventoryCheckEvery = 5 * time.Minute
	maxBackoff          = 60 * time.Second
	defaultIntervalS    = 15
	unauthorizedDelay   = 60 * time.Second
)

// Test hooks.
var (
	intervalOverride time.Duration
	backoffFn        = nextBackoff
	readKey          = config.ReadKey
	unauthorizedWait = unauthorizedDelay
)

// nextBackoff doubles cur (starting at 1 s), capped at 60 s, with +-20 % jitter.
func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if cur <= 0 {
		next = time.Second
	}
	if next > maxBackoff {
		next = maxBackoff
	}
	return time.Duration(float64(next) * (0.8 + 0.4*rand.Float64()))
}

type sampler interface {
	Sample(ctx context.Context, now time.Time) wire.Sample
}

// Run collects and sends until ctx is cancelled. It never returns an error
// for transient or auth failures; it keeps retrying.
func Run(ctx context.Context, cfg config.Config, c *client.Client, col *collect.Collector, version string) error {
	return run(ctx, cfg, c, col, func(ctx context.Context) wire.Inventory { return collect.Inventory(ctx, version) })
}

func run(ctx context.Context, cfg config.Config, c *client.Client, col sampler, inv func(context.Context) wire.Inventory) error {
	interval := time.Duration(cfg.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = defaultIntervalS * time.Second
	}
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	q := buffer.New(bufferMaxAge)

	var (
		lastInvHash  [32]byte
		lastInvSent  time.Time
		haveInv      bool
		lastInvCheck time.Time
		nextSend     time.Time
		unauth       bool
		backoff      time.Duration
	)

	// sendInventory always sends the full inventory (PUT replaces hostname/ip).
	// It re-sends when the JSON hash changed or an hour has passed.
	sendInventory := func(now time.Time) {
		v := inv(ctx)
		b, _ := json.Marshal(v)
		h := sha256.Sum256(b)
		if haveInv && h == lastInvHash && now.Sub(lastInvSent) < inventoryEvery {
			return
		}
		err := c.PutInventory(ctx, v)
		switch {
		case err == nil:
			lastInvHash, lastInvSent, haveInv = h, now, true
		case errors.Is(err, client.ErrRejected):
			// Server will not take this inventory; do not hammer it.
			log.Printf("inventory rejected: %v", err)
			lastInvHash, lastInvSent, haveInv = h, now, true
		case errors.Is(err, client.ErrUnauthorized):
			log.Printf("agent key rejected (revoked or server deleted) — re-enroll with a new token")
		default:
			log.Printf("inventory send failed: %v", err)
		}
	}

	t := time.NewTicker(interval)
	defer t.Stop()
	first := true
	for {
		if !first {
			select {
			case <-ctx.Done():
				return nil
			case <-t.C:
			}
		}
		first = false
		if ctx.Err() != nil {
			return nil
		}
		now := time.Now()
		if unauth && now.Before(nextSend) {
			// A re-enroll may have written a new key while we wait: use it at once.
			if k, kerr := readKey(); kerr == nil && k != "" && k != c.Key {
				log.Printf("agent key file changed; retrying with the new key")
				c.Key = k
				nextSend = time.Time{}
			}
		}
		if now.Before(nextSend) {
			// Still backing off: keep sampling so the outage is covered.
			q.Prune(now)
			q.Push(col.Sample(ctx, now))
			continue
		}
		if !haveInv || now.Sub(lastInvCheck) >= inventoryCheckEvery {
			lastInvCheck = now
			sendInventory(now)
		}

		// One goroutine: Prune -> Push -> Batch -> send -> Commit.
		if n := q.Prune(now); n > 0 {
			log.Printf("buffer: dropped %d samples older than %s", n, bufferMaxAge)
		}
		q.Push(col.Sample(ctx, now))
		batch := q.Batch(maxBatchValues)
		resp, err := c.SendMetrics(ctx, batch)
		if errors.Is(err, client.ErrUnauthorized) {
			// The key file may have been replaced by a re-enroll: switch and retry now.
			if k, kerr := readKey(); kerr == nil && k != "" && k != c.Key {
				log.Printf("agent key file changed; retrying with the new key")
				c.Key = k
				resp, err = c.SendMetrics(ctx, batch)
			}
		}
		unauth = errors.Is(err, client.ErrUnauthorized)
		switch {
		case err == nil:
			q.Commit(len(batch))
			backoff = 0
			nextSend = time.Time{}
			if resp.Dropped > 0 {
				log.Printf("API dropped %d points outside its time window — check this host's clock", resp.Dropped)
			}
		case errors.Is(err, client.ErrRejected):
			q.Commit(len(batch))
			log.Printf("batch of %d samples rejected and discarded: %v", len(batch), err)
		case errors.Is(err, client.ErrUnauthorized):
			log.Printf("agent key rejected (revoked or server deleted) — re-enroll with a new token")
			nextSend = now.Add(unauthorizedWait)
		default:
			if ctx.Err() != nil {
				return nil
			}
			backoff = backoffFn(backoff)
			log.Printf("send failed (%d buffered), retrying in %s: %v", q.Len(), backoff.Round(time.Millisecond), err)
			nextSend = now.Add(backoff)
		}
	}
}
