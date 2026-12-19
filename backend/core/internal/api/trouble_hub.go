package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// troubleHub tracks which resources should get SetStoreDetail, plus a
// rolling-hour budget of detail seconds. Process-wide like agentStreams.
type troubleHub struct {
	mu sync.Mutex
	// open[resourceID] = true when Sync saw firing/acknowledged alerts.
	open map[string]bool
	// credits[resourceID] = detail time chunks (for hourly cap).
	credits map[string][]troubleCredit
}

type troubleCredit struct {
	at  time.Time
	sec int
}

func newTroubleHub() *troubleHub {
	return &troubleHub{
		open:    make(map[string]bool),
		credits: make(map[string][]troubleCredit),
	}
}

// troubleState is the process-wide hub (name avoids clashing with the type).
var troubleState = newTroubleHub()

// Sync refreshes whether resourceID has open trouble alerts.
// Task 3/4 will poke the agent stream after this; for now it only updates state.
func (h *troubleHub) Sync(ctx context.Context, q *sqlc.Queries, resourceID pgtype.UUID) {
	if !resourceID.Valid {
		return
	}
	n, err := q.CountOpenTroubleAlerts(ctx, resourceID)
	if err != nil {
		log.Printf("trouble hub: count open alerts: %v", err)
		return
	}
	rid := resourceID.String()
	h.mu.Lock()
	h.open[rid] = n > 0
	h.mu.Unlock()
	agentStreams.pokeDetail(rid)
}

// Wanted is true when the resource has open trouble alerts and is under the hourly cap.
func (h *troubleHub) Wanted(resourceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.open[resourceID] {
		return false
	}
	return h.usedSecondsLocked(resourceID, time.Now()) < troubleDetailMaxSecondsPerHour
}

// Credit records sec seconds of detail usage (call from the stream renew loop in Task 3).
func (h *troubleHub) Credit(resourceID string, sec int) {
	if sec <= 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.credits[resourceID] = append(h.credits[resourceID], troubleCredit{at: time.Now(), sec: sec})
}

func (h *troubleHub) usedSecondsLocked(resourceID string, now time.Time) int {
	cut := now.Add(-time.Hour)
	list := h.credits[resourceID]
	sum := 0
	kept := list[:0]
	for _, c := range list {
		if c.at.After(cut) {
			kept = append(kept, c)
			sum += c.sec
		}
	}
	h.credits[resourceID] = kept
	return sum
}