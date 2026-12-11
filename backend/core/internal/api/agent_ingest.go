package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// agentInventory is what a host agent reports about its machine, at enroll
// time and later with its reports.
type agentInventory struct {
	Hostname     string      `json:"hostname"`
	OS           string      `json:"os"`
	Kernel       string      `json:"kernel"`
	CPUModel     string      `json:"cpuModel"`
	CPUCores     int         `json:"cpuCores"`
	MemoryBytes  uint64      `json:"memoryBytes"`
	PrimaryIP    string      `json:"primaryIp"`
	IPs          []string    `json:"ips"`
	MACs         []string    `json:"macs"`
	Disks        []agentDisk `json:"disks"`
	Vendor       string      `json:"vendor"`
	Model        string      `json:"model"`
	AgentVersion string      `json:"agentVersion"`
}

type agentDisk struct {
	Mount      string `json:"mount"`
	TotalBytes uint64 `json:"totalBytes"`
}

const (
	maxHostnameLen = 253
	maxStringLen   = 255
	maxListLen     = 256
)

// cleanString strips control characters and caps the string at max runes.
func cleanString(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

func cleanList(in []string) []string {
	if len(in) > maxListLen {
		in = in[:maxListLen]
	}
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = cleanString(v, maxStringLen)
	}
	return out
}

// fields returns the agent-owned resource fields: hostname, ip and the
// agent-owned attribute keys (merged into resources.attributes with ||).
// Vendor and model are not included: after creation they belong to people.
// An invalid PrimaryIP gives a nil ip. attrs is always a JSON object.
func (inv agentInventory) fields() (hostname string, ip *netip.Addr, attrs []byte) {
	hostname = cleanString(strings.TrimSpace(inv.Hostname), maxHostnameLen)
	if addr, err := netip.ParseAddr(strings.TrimSpace(cleanString(inv.PrimaryIP, maxStringLen))); err == nil {
		ip = &addr
	}

	disks := inv.Disks
	if len(disks) > maxListLen {
		disks = disks[:maxListLen]
	}
	disks = append([]agentDisk{}, disks...)
	for i := range disks {
		disks[i].Mount = cleanString(disks[i].Mount, maxStringLen)
	}
	attrs, err := json.Marshal(map[string]any{
		"os":           cleanString(inv.OS, maxStringLen),
		"kernel":       cleanString(inv.Kernel, maxStringLen),
		"cpuModel":     cleanString(inv.CPUModel, maxStringLen),
		"cpuCores":     inv.CPUCores,
		"memoryBytes":  inv.MemoryBytes,
		"agentVersion": cleanString(inv.AgentVersion, maxStringLen),
		"ips":          cleanList(inv.IPs),
		"macs":         cleanList(inv.MACs),
		"disks":        disks,
	})
	if err != nil { // cannot happen for these types; keep the NOT NULL contract
		attrs = []byte(`{}`)
	}
	return hostname, ip, attrs
}

const (
	maxMetricValues  = 5000
	maxMetricNameLen = 64
	maxDeviceLen     = 128
	maxFutureSkew    = 5 * time.Minute
	// The agent's disk buffer keeps at most 24 h, so nothing older is ever
	// sent; the 1 h margin covers a late flush. The roll-up refresh windows
	// (26 h / 27 h) are sized from this, so every accepted point reaches them.
	maxPointAge = 25 * time.Hour
)

var metricNamePattern = regexp.MustCompile(`^[a-z0-9._]+$`)

type metricValue struct {
	Name   string  `json:"name"`
	Device string  `json:"device"`
	Value  float64 `json:"value"`
}

type metricSample struct {
	Time   time.Time     `json:"time"`
	Values []metricValue `json:"values"`
}

type metricsRequest struct {
	Samples []metricSample `json:"samples"`
}

// POST /agent/v1/metrics. The whole request is validated first (any bad
// name, device or value is a 400); then points outside the accepted time
// window are dropped and the rest are inserted at once. Points that already
// exist (same resource, name, device and time: an agent's resend after a lost
// reply) are skipped and counted as duplicates. The resource always comes
// from the agent key, never from the body.
func handleAgentMetrics(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := agentFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
		var body metricsRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		if err := validateSamples(body.Samples); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		accepted, duplicates, dropped, err := ingestSamples(r.Context(), q, id.ResourceID, body.Samples, time.Now())
		if err != nil {
			log.Printf("agent metrics: insert: %v", err)
			http.Error(w, "could not store metrics", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{
			"accepted":   accepted,
			"duplicates": duplicates,
			"dropped":    dropped,
		})
	}
}

// validateSamples checks a whole report before anything is stored. Its error
// text is what the agent sees (REST 400 body, gRPC Ack.reason).
func validateSamples(samples []metricSample) error {
	total := 0
	for _, s := range samples {
		total += len(s.Values)
		if total > maxMetricValues {
			return errors.New("too many values in one request")
		}
		for _, v := range s.Values {
			if len(v.Name) == 0 || len(v.Name) > maxMetricNameLen || !metricNamePattern.MatchString(v.Name) {
				return errors.New("invalid metric name")
			}
			if len(v.Device) > maxDeviceLen {
				return errors.New("device too long")
			}
			if math.IsNaN(v.Value) || math.IsInf(v.Value, 0) {
				return errors.New("invalid metric value")
			}
		}
	}
	return nil
}

// ingestSamples stores already-validated samples for one resource. Points
// outside the time window (relative to now) are dropped; points that already
// exist are skipped and counted as duplicates. err is a database failure.
func ingestSamples(ctx context.Context, q *sqlc.Queries, resourceID pgtype.UUID, samples []metricSample, now time.Time) (accepted, duplicates, dropped int, err error) {
	points := sqlc.InsertMetricPointsSkipDuplicatesParams{ResourceID: resourceID}
	for _, s := range samples {
		if s.Time.After(now.Add(maxFutureSkew)) || s.Time.Before(now.Add(-maxPointAge)) {
			dropped += len(s.Values)
			continue
		}
		for _, v := range s.Values {
			points.Times = append(points.Times, pgtype.Timestamptz{Time: s.Time, Valid: true})
			points.Names = append(points.Names, v.Name)
			points.Devices = append(points.Devices, v.Device)
			points.Vals = append(points.Vals, v.Value)
		}
	}
	if len(points.Times) == 0 {
		return 0, 0, dropped, nil
	}
	n, err := q.InsertMetricPointsSkipDuplicates(ctx, points)
	if err != nil {
		return 0, 0, 0, err
	}
	return int(n), len(points.Times) - int(n), dropped, nil
}

// PUT /agent/v1/inventory: refresh the agent-owned fields only (hostname, ip
// and agent attribute keys); name, tags, status and the rest stay with people.
func handleAgentInventory(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := agentFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, agentBodyLimit)
		var inv agentInventory
		if err := json.NewDecoder(r.Body).Decode(&inv); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		hostname, ip, attrs := inv.fields()
		if err := q.UpdateResourceInventory(r.Context(), sqlc.UpdateResourceInventoryParams{
			Hostname: hostname, Ip: ip, Attrs: attrs, ID: id.ResourceID,
		}); err != nil {
			log.Printf("agent inventory: %v", err)
			http.Error(w, "could not update inventory", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
