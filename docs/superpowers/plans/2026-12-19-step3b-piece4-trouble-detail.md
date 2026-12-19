# Step 3b Piece 4: Trouble 2 s detail — Implementation Plan

> **You (owner) implement DIY:** create/edit files, paste each block, run the check, tick, next step.  
> Agent helps if stuck; frontend is not required for Done-when.

**Goal:** While an alert is firing/acknowledged, core sends `SetStoreDetail`; agent stores **2 s** samples into `metric_points` until stop / TTL / hourly cap.

**Architecture:** proto `SetStoreDetail` → core hub + evaluator poke → agent stream renew (like `SetLive`) → agent detail sampler → existing `Batch` / disk buffer → ingest.

**Tech stack:** Go, Connect/gRPC proto, existing agent buffer, Timescale `metric_points`.

**Spec:** [2026-12-19-step3b-piece4-trouble-detail.md](../specs/2026-12-19-step3b-piece4-trouble-detail.md) (approved 2026-12-19).

## Global constraints (v1)

- Trigger: any open alert with status `firing` or `acknowledged` on that resource.
- Interval **2 s**; TTL **60 s**; renew every **30 s** while wanted (same idea as live).
- Per-event: keep renewing while open; no separate “5 min then force stop” beyond cap (simpler). Cap is the hard brake.
- Hourly cap: **≤ 15 min** of detail time per resource per rolling hour (env).
- Store **all** series (normal sample → buffer), not LiveSample.
- Old agents ignore unknown field → stay on 15 s.

## Review focus

- Firing alert + new agent → ~2 s spacing in DB for that window.
- Resolve → back to ~15 s.
- Cap → stop detail; 15 s continues; one log line.
- Live watch + detail can both run; live still never stored.
- `cpu.max` still only on 15 s path (detail samples need not add cpu.max every 2 s — optional; v1: detail uses full Sample without peak attach to avoid double-counting peaks).

## Todo overview

| # | Task | Done when |
|---|------|-----------|
| 1 | Proto `SetStoreDetail` + regenerate | `go build` sees new type |
| 2 | Core timings + `troubleWanted` hub + cap | unit-ish / compile |
| 3 | Agent stream send/renew `SetStoreDetail` | log on/off |
| 4 | Evaluator / resolve pokes hub | fire → poke; resolve last → stop |
| 5 | Agent detail sampler → buffer | journal “store detail on” |
| 6 | VM Done-when | SQL spacing + cap |
| 7 | Docs + agent version note + commit sms | PLAN/PHASE3/STATUS |

---

## Files

| File | Action |
|------|--------|
| `backend/proto/nexus/agent/v1/agent.proto` | Add `SetStoreDetail` + `ServerMessage` field |
| `backend/proto/gen/...` | `buf generate` |
| `backend/core/internal/api/timings.go` | Trouble env knobs |
| `backend/core/internal/api/trouble_hub.go` | **New** — wanted + rolling-hour seconds |
| `backend/core/internal/api/agent_hub.go` | Optional: reuse `liveChanged` or add `troubleChanged` — **v1: reuse `pokeLive` channel renamed conceptually as “recheck server→agent commands”** — add `pokeTrouble` that signals same `liveChanged` OR new chan. Prefer **new `detailChanged` chan** on `agentStream` to avoid coupling. |
| `backend/core/internal/api/agent_grpc.go` | `sendDetail` + renew ticker |
| `backend/core/internal/api/alerts_eval.go` | After open/touch/resolve → `troubleHub.Sync(resourceID)` |
| `backend/core/internal/db/queries/alerts.sql` | `CountOpenTroubleAlerts` for resource |
| `backend/agent/internal/runner/detail.go` | **New** — sampler → buffer |
| `backend/agent/internal/runner/runner.go` | Wire ctl channel + start goroutine |
| `PLAN.md`, `docs/PHASE3.md`, `docs/STATUS.md` | Mark Piece 4 |

---

### Task 1: Proto

- [x] **Step 1.1 — Edit** `backend/proto/nexus/agent/v1/agent.proto`

Append after `SetLive`:

```protobuf
// Start, renew or stop trouble detail storage. interval_seconds 0 = stop.
// Agent stops by itself if no renewal arrives within ttl_seconds.
// Samples go through Batch / disk buffer (stored), not LiveSample.
message SetStoreDetail {
  uint32 interval_seconds = 1;
  uint32 ttl_seconds = 2;
}
```

In `ServerMessage` oneof add:

```protobuf
    SetStoreDetail set_store_detail = 3;
```

Update the comment on `ServerMessage` to mention agents older than this piece ignore `SetStoreDetail`.

- [x] **Step 1.2 — Regenerate** (from `backend/proto`): `buf generate` ✅

- [x] **Step 1.3 — Check** — `go build ./...` in core + agent ✅; generated `SetStoreDetail` present.

---

### Task 2: Core timings + trouble hub

- [x] **Step 2.1 — Add vars** in `timings.go` (with the live ones):

```go
	// TROUBLE_DETAIL_INTERVAL_SECONDS — store detail sample rate while armed.
	troubleDetailIntervalSeconds uint32 = 2
	// TROUBLE_DETAIL_TTL_SECONDS — agent stops detail if no renewal.
	troubleDetailTTLSeconds uint32 = 60
	// TROUBLE_DETAIL_RENEW_EVERY_SECONDS — how often core re-sends SetStoreDetail.
	troubleDetailRenewEvery = 30 * time.Second
	// TROUBLE_DETAIL_MAX_SECONDS_PER_HOUR — hard cap per resource per rolling hour.
	troubleDetailMaxSecondsPerHour = 15 * 60
```

Load them in `LoadTimings()` via `envUint32` / `envSeconds` / `envInt` as appropriate.  
(`envInt` for max seconds is fine.)

- [x] **Step 2.2 — Create** `backend/core/internal/api/trouble_hub.go`

Responsibilities:

- `Sync(ctx, q, resourceID)` — query count of open alerts (`status IN ('firing','acknowledged')`) for resource; set wanted true/false; `pokeDetail(resourceID)`.
- `Wanted(resourceID) bool` — true if Sync said open alerts exist **and** hourly cap not exhausted.
- `NoteDetailSecond(resourceID)` or better: track when detail is **on** in the stream loop (add elapsed on each renew while on) — simplest v1: in stream loop, while `detailOn`, every renew add `troubleDetailRenewEvery` seconds to a rolling window map; if `used >= max`, `Wanted` becomes false until window slides.

Rolling hour: keep `[]time.Time` of “detail chunks started” or a counter of seconds with timestamps; prune older than 1h.

```go
package api

// troubleHub: which resources should get SetStoreDetail, plus hourly cap.
// Process-wide var troubleHub = newTroubleHub()
```

- [x] **Step 2.3 — sqlc** — add to `alerts.sql`:

```sql
-- name: CountOpenTroubleAlerts :one
SELECT count(*)::bigint AS n
FROM alerts
WHERE resource_id = $1
  AND status IN ('firing', 'acknowledged');
```

```bash
cd backend/core && sqlc generate
```

- [x] **Step 2.4 — Check** `go build ./...` in `backend/core`. ✅

---

### Task 3: Agent stream sends `SetStoreDetail`

- [x] **Step 3.1 — Extend hub** (`agent_hub.go`) with `detailChanged` + `pokeDetail` (keep `pokeLive`) ✅
- [x] **Step 3.2 — Wire send/renew** in Connect loop ✅
- [x] **Step 3.3 — Sync pokes** `pokeDetail` ✅ · `go build` ✅

---

### Task 4: Evaluator pokes Sync

- [x] **Step 4.1 — In** `evaluateRule` after successful `OpenAlert` / `TouchOpenAlert` / `ResolveAlert` / silence paths that change open set:

```go
troubleHub.Sync(ctx, q, rule.ResourceID.String())
```

Helper that takes `pgtype.UUID` → string.

Also call `Sync` when ack/assign handlers change status? Ack stays open → still wanted. Resolve/silence from HTTP handlers must `Sync` too (`alerts.go` action handlers).

- [ ] **Step 4.2 — Check** restart core; open firing alert → stream log `store detail on` (after Task 5 agent understands it).

---

### Task 5: Agent detail sampler

- [ ] **Step 5.1 — Create** `backend/agent/internal/runner/detail.go`

Copy structure from `live.go`, but on tick:

```go
s := a.detailCol.Sample(ctx, time.Now())
// push to disk buffer like sampleOnce (reuse pushSample), signal session
```

Use a **separate** collector (`detailCol`) so rates don’t skew the 15 s sampler.

Handle `SetStoreDetail` from session (divert like SetLive in `runner.go` receive loop).

- [ ] **Step 5.2 — Wire** in `newAgent` / `Run`: `detailCtl`, `detailCol`, `go a.detailSampler(ctx)`.
- [ ] **Step 5.3 — Bump** agent version string if you have one (e.g. `0.5.0`) in the usual place.
- [ ] **Step 5.4 — Check** `go build ./...` in `backend/agent`.

---

### Task 6: VM Done-when

1. Deploy/restart **new core** + **new agent** on TESTING SERVER (or local agent against core).
2. Ensure a rule is firing (disk 5% or lower CPU threshold).
3. Core log: `store detail on` for that agent.
4. Agent log: `store detail sampling on (every 2s)`.
5. SQL (adjust resource id):

```sql
SELECT time, name, device, value
FROM metric_points
WHERE resource_id = 'RESOURCE_UUID'
  AND time > now() - interval '10 minutes'
  AND name = 'cpu.usage_pct'
ORDER BY time DESC
LIMIT 40;
```

Expect many rows ~2 s apart while detail is on (mixed with 15 s points — look at gaps).

6. Resolve all open alerts for that host → logs `store detail off` → gaps return to ~15 s.
7. Optional: leave firing and wait past 15 min detail budget → off while still firing; 15 s continues.

---

### Task 7: Docs + commit sms

- [ ] Mark Piece 4 done in `PLAN.md`, `docs/PHASE3.md`, `docs/STATUS.md`, task file.
- [ ] Note in live-connections design: Piece 4 built.
- [ ] Commit sms (example):

```
feat(agent,core): store 2s metric detail while alerts fire (3b piece 4)

Core sends SetStoreDetail on the agent stream when a resource has
open alerts; agent writes dense samples via Batch until resolve/TTL/hourly cap.
```

---

## Suggested commit split

1. proto + gen  
2. core hub + stream + evaluator/HTTP Sync  
3. agent detail sampler + version  
4. docs  

---

**Start here:** Task 1 Step 1.1 (proto edit) → 1.2 `buf generate` → 1.3 build.
