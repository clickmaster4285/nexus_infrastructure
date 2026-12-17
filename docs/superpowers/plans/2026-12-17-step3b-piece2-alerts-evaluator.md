# Step 3b Piece 2: Alerts table + evaluator — Implementation Plan

> **You (owner) implement DIY:** create files, paste each block, run the check, tick, next step.  
> Fill migration SQL **before** the first `goose up` (Piece 1 lesson).

**Goal:** Enabled threshold rules open/resolve `alerts` rows from latest metrics; prove with curl.

**Architecture:** goose `alerts` → sqlc → evaluator goroutine from `main` (15 s tick) → thin `GET /api/alerts`.

**Tech stack:** Go, chi, sqlc, goose, Postgres/Timescale (`metric_points`).

**Spec:** [2026-12-17-step3b-alert-rules.md](../specs/2026-12-17-step3b-alert-rules.md) § Piece 2 (approved 2026-12-17).

## Global constraints

- Operator v1: only `>` (same as rules).
- Device for metric lookup: `''` (CPU metrics).
- At most one `firing` alert per `rule_id`.
- Soft-deleted / disabled rules are ignored.
- Owner runs goose; test on `:5000` after restart (or `:5099` if preferred).
- No frontend in this piece.

## Review focus

- Two ticks while still bad → still **one** firing row.
- `durationSeconds: 60` → no open on first bad tick.
- Disabled rule → no new firing.
- Soft-deleted rule → ignored.
- Recover → same row becomes `resolved` (not deleted).

## Todo overview

| # | Task | Done when |
|---|------|-----------|
| 1 | Migration `alerts` | goose up; `\d alerts` |
| 2 | sqlc queries + generate | `Alert` type + query methods |
| 3 | Evaluator package/loop | unit-style logic ready; wired from main |
| 4 | `GET /api/alerts` + router | list returns JSON |
| 5 | VM Done-when | fire + resolve via curl |
| 6 | Docs | PLAN / PHASE3 / STATUS |

---

## Files

| File | Action |
|------|--------|
| `backend/core/migrations/YYYYMMDDHHMMSS_create_alerts.sql` | **Create** via `goose create` |
| `backend/core/internal/db/queries/alerts.sql` | **Create** (+ maybe extend `alert_rules.sql` / `metrics.sql`) |
| `backend/core/internal/db/sqlc/*` | **Generate** |
| `backend/core/internal/api/alerts_eval.go` (or `internal/alerter/`) | **Create** — tick loop |
| `backend/core/internal/api/alerts.go` | **Create** — list handler |
| `backend/core/cmd/server/main.go` | **Modify** — start evaluator |
| `backend/core/internal/api/router.go` | **Modify** — `GET /api/alerts` |
| `PLAN.md`, `docs/PHASE3.md`, … | **Modify** |

---

### Task 1: Migration

- [ ] **Step 1.1 — Scaffold** (from `backend/core`):

```bash
goose -dir migrations create create_alerts sql
```

- [ ] **Step 1.2 — Paste into the new file** (replace empty Up/Down) **before** `goose up`:

```sql
-- +goose Up
-- Firing / resolved alerts from threshold rules (Step 3b Piece 2).
CREATE TABLE alerts (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id       UUID NOT NULL REFERENCES alert_rules (id) ON DELETE RESTRICT,
    resource_id   UUID NOT NULL REFERENCES resources (id) ON DELETE RESTRICT,
    status        TEXT NOT NULL DEFAULT 'firing'
                  CHECK (status IN ('firing', 'resolved')),
    severity      TEXT NOT NULL
                  CHECK (severity IN ('critical', 'warning', 'info')),
    metric_name   TEXT NOT NULL CHECK (metric_name <> ''),
    threshold     DOUBLE PRECISION NOT NULL,
    value         DOUBLE PRECISION NOT NULL,
    opened_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at   TIMESTAMPTZ NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT alerts_resolved_at_check CHECK (
        (status = 'firing' AND resolved_at IS NULL) OR
        (status = 'resolved' AND resolved_at IS NOT NULL)
    )
);

-- One open alert per rule.
CREATE UNIQUE INDEX alerts_one_firing_per_rule
    ON alerts (rule_id)
    WHERE status = 'firing';

CREATE INDEX alerts_opened_at_idx ON alerts (opened_at DESC);
CREATE INDEX alerts_resource_idx ON alerts (resource_id);

-- +goose Down
DROP TABLE IF EXISTS alerts;
```

- [ ] **Step 1.3 — Apply**

```bash
export DATABASE_URL="$(grep -E '^DATABASE_URL=' ../../.env | cut -d= -f2-)"
goose -dir migrations postgres "$DATABASE_URL" up
```

- [ ] **Step 1.4 — Check:** `\d alerts` / pgAdmin shows the table.

---

### Task 2: sqlc queries

**Create** `backend/core/internal/db/queries/alerts.sql` and add to `alert_rules.sql` / `metrics.sql` as needed.

- [ ] **Step 2.1 — `alerts.sql`** (paste):

```sql
-- name: ListAlerts :many
SELECT * FROM alerts
ORDER BY opened_at DESC;

-- name: GetFiringAlertByRule :one
SELECT * FROM alerts
WHERE rule_id = $1 AND status = 'firing';

-- name: OpenAlert :one
INSERT INTO alerts (
    rule_id, resource_id, status, severity, metric_name, threshold, value, opened_at, updated_at
) VALUES (
    $1, $2, 'firing', $3, $4, $5, $6, now(), now()
)
RETURNING *;

-- name: TouchFiringAlert :one
UPDATE alerts SET
    value = $2,
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;

-- name: ResolveAlert :one
UPDATE alerts SET
    status = 'resolved',
    value = $2,
    resolved_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;
```

- [ ] **Step 2.2 — Append to `alert_rules.sql`:**

```sql
-- name: ListEnabledAlertRules :many
SELECT * FROM alert_rules
WHERE deleted_at IS NULL AND enabled = TRUE
ORDER BY created_at;
```

- [ ] **Step 2.3 — Append to `metrics.sql`:**

```sql
-- name: LatestMetricValue :one
-- Newest point for one series in the last 15 minutes (evaluator).
SELECT value, time
FROM metric_points
WHERE resource_id = $1
  AND name = $2
  AND device = $3
  AND time > now() - interval '15 minutes'
ORDER BY time DESC
LIMIT 1;
```

- [ ] **Step 2.4 — Generate**

```bash
cd backend/core && sqlc generate
```

---

### Task 3: Evaluator

**Create** `backend/core/internal/api/alerts_eval.go` (same `api` package so it can use pool + sqlc easily).

- [ ] **Step 3.1 — API:** `func StartAlertEvaluator(ctx context.Context, pool *pgxpool.Pool)`  
  Loop: `select` on `ctx.Done()` or `time.After(15 * time.Second)` → `evaluateOnce(ctx, q)`.

- [ ] **Step 3.2 — `evaluateOnce`:**  
  ListEnabledAlertRules → for each rule call `evaluateRule`. Keep `map[uuid]time.Time` for duration (package-level mutex or struct field on evaluator).

- [ ] **Step 3.3 — `evaluateRule`:**  
  `LatestMetricValue(resource, metricName, "")` → no row = skip (leave firing alone).  
  `bad := value > threshold`.  
  Apply duration gate.  
  GetFiringAlertByRule: open / touch / resolve as in the spec.

- [ ] **Step 3.4 — Wire `main.go`:** after pool connect, `go api.StartAlertEvaluator(context.Background(), pool)` (or a cancelable root ctx if you add shutdown later). Log `"alert evaluator started (15s)"`.

- [ ] **Step 3.5 — Build:** `go build -o /tmp/nexus-core ./cmd/server/`

---

### Task 4: List endpoint

- [ ] **Step 4.1 —** `alerts.go`: `publicAlert`, `alertToPublic`, `handleListAlerts` (mirror list rules).
- [ ] **Step 4.2 —** Router inside `requireAuth`:

```go
pr.Get("/api/alerts", handleListAlerts(pool))
```

- [ ] **Step 4.3 —** Restart API; `curl …/api/alerts` → `[]` or existing rows.

---

### Task 5: VM Done-when

- [ ] Recreate rule (enabled, `cpu.max`, threshold low enough e.g. `50`, `durationSeconds` null).
- [ ] On VM: `timeout 90 yes > /dev/null` (or similar).
- [ ] Within ~45 s: `GET /api/alerts` shows `firing`.
- [ ] After load stops + a few ticks: same alert `resolved`.
- [ ] Confirm only one firing row while load continues.

---

### Task 6: Docs

- [ ] Mark Piece 2 done in `PLAN.md`, `docs/PHASE3.md`, this plan, spec Done-when, `STATUS.md`.
- [ ] Commit message (owner commits when ready):

```
feat(core): alert evaluator opens and resolves alerts (3b piece 2)

Evaluate enabled threshold rules against latest metrics every 15s.
```

---

## After Piece 2

Stop. Next design/plan: **Piece 3** (full alerts API + frontend off mocks).
