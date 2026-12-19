package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"
)

// Live / poll / watch timings. Defaults match the live-connections design.
// Call LoadTimings() from main after godotenv so root .env overrides apply.
// Vars (not consts) so scratch tests can shorten renew/heartbeat. The browser
// loads the same values from GET /api/config/timings (React Query cache).
var (
	// TROUBLE_DETAIL_INTERVAL_SECONDS — store detail sample rate while armed (SetStoreDetail).
	troubleDetailIntervalSeconds uint32 = 2
	// TROUBLE_DETAIL_TTL_SECONDS — agent stops detail if no SetStoreDetail renewal.
	troubleDetailTTLSeconds uint32 = 60
	// TROUBLE_DETAIL_RENEW_EVERY_SECONDS — how often core re-sends SetStoreDetail.
	troubleDetailRenewEvery = 30 * time.Second
	// TROUBLE_DETAIL_MAX_SECONDS_PER_HOUR — hard cap of detail time per resource per rolling hour.
	troubleDetailMaxSecondsPerHour = 15 * 60
	// LIVE_INTERVAL_SECONDS — how often the agent samples while watched (SetLive).
	liveIntervalSeconds uint32 = 2
	// LIVE_TTL_SECONDS — agent stops live by itself if no SetLive renewal.
	liveTTLSeconds uint32 = 60
	// LIVE_RENEW_EVERY_SECONDS — how often the core re-sends SetLive while watched.
	liveRenewEvery = 30 * time.Second
	// WATCH_HEARTBEAT_SECONDS — empty WatchMetrics messages so the browser knows the stream is up.
	watchHeartbeatEvery = 20 * time.Second
	// AGENT_INTERVAL_SECONDS — stored 15 s sampler (enroll response + normal history).
	agentIntervalSeconds = 15
	// Browser-facing (also served on /api/config/timings).
	metricsPollMs      = 15_000
	pageIdleMs         = 600_000
	watchStallMs       = 45_000
	liveStatusWindowMs = 6_000
)

// LoadTimings reads timing env vars into the package vars. Must run after
// godotenv.Load in cmd/server (init would run too early and ignore .env).
func LoadTimings() {
	troubleDetailIntervalSeconds = envUint32("TROUBLE_DETAIL_INTERVAL_SECONDS", troubleDetailIntervalSeconds)
	troubleDetailTTLSeconds = envUint32("TROUBLE_DETAIL_TTL_SECONDS", troubleDetailTTLSeconds)
	troubleDetailRenewEvery = envSeconds("TROUBLE_DETAIL_RENEW_EVERY_SECONDS", troubleDetailRenewEvery)
	troubleDetailMaxSecondsPerHour = envInt("TROUBLE_DETAIL_MAX_SECONDS_PER_HOUR", troubleDetailMaxSecondsPerHour)
	liveIntervalSeconds = envUint32("LIVE_INTERVAL_SECONDS", liveIntervalSeconds)
	liveTTLSeconds = envUint32("LIVE_TTL_SECONDS", liveTTLSeconds)
	liveRenewEvery = envSeconds("LIVE_RENEW_EVERY_SECONDS", liveRenewEvery)
	watchHeartbeatEvery = envSeconds("WATCH_HEARTBEAT_SECONDS", watchHeartbeatEvery)
	agentIntervalSeconds = envInt("AGENT_INTERVAL_SECONDS", agentIntervalSeconds)
	metricsPollMs = envInt("METRICS_POLL_MS", metricsPollMs)
	pageIdleMs = envInt("PAGE_IDLE_MS", pageIdleMs)
	watchStallMs = envInt("WATCH_STALL_MS", watchStallMs)
	liveStatusWindowMs = envInt("LIVE_STATUS_WINDOW_MS", liveStatusWindowMs)
}

// handleConfigTimings returns the timing knobs the UI should use (one source: .env).
func handleConfigTimings(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"liveIntervalSeconds":    liveIntervalSeconds,
		"liveTtlSeconds":         liveTTLSeconds,
		"liveRenewEverySeconds":  int(liveRenewEvery / time.Second),
		"watchHeartbeatSeconds":  int(watchHeartbeatEvery / time.Second),
		"agentIntervalSeconds":   agentIntervalSeconds,
		"metricsPollMs":          metricsPollMs,
		"pageIdleMs":             pageIdleMs,
		"watchStallMs":           watchStallMs,
		"liveStatusWindowMs":     liveStatusWindowMs,
	})
}

func envUint32(key string, def uint32) uint32 {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 {
		return def
	}
	return uint32(n)
}

func envInt(key string, def int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func envSeconds(key string, def time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return time.Duration(n) * time.Second
}
