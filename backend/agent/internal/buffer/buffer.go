// Package buffer is a small in-memory queue holding samples that have not yet
// been accepted by the core, bounded by age.
package buffer

import (
	"sync"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

type Queue struct {
	mu     sync.Mutex
	maxAge time.Duration
	items  []wire.Sample
}

func New(maxAge time.Duration) *Queue { return &Queue{maxAge: maxAge} }

func (q *Queue) Push(s wire.Sample) {
	q.mu.Lock()
	q.items = append(q.items, s)
	q.mu.Unlock()
}

// Batch returns the oldest samples whose total value count stays within
// maxValues, without removing them. Samples are never split; at least one is
// returned when the queue is non-empty.
func (q *Queue) Batch(maxValues int) []wire.Sample {
	q.mu.Lock()
	defer q.mu.Unlock()
	total, n := 0, 0
	for _, s := range q.items {
		if n > 0 && total+len(s.Values) > maxValues {
			break
		}
		total += len(s.Values)
		n++
	}
	out := make([]wire.Sample, n)
	copy(out, q.items[:n])
	return out
}

// Commit removes the first n samples.
func (q *Queue) Commit(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if n > len(q.items) {
		n = len(q.items)
	}
	if n <= 0 {
		return
	}
	q.items = append([]wire.Sample(nil), q.items[n:]...)
}

// Prune drops samples older than maxAge and returns how many were dropped.
func (q *Queue) Prune(now time.Time) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	cutoff := now.Add(-q.maxAge)
	kept := q.items[:0:0]
	for _, s := range q.items {
		if !s.Time.Before(cutoff) {
			kept = append(kept, s)
		}
	}
	dropped := len(q.items) - len(kept)
	q.items = kept
	return dropped
}

func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}
