# Step 3b Piece 3: Alerts API + Alerts page — Implementation Plan

> **Split:** Owner DIY = **backend** tasks (1–5). Agent = **frontend** task 6 after backend curl Done-when.  
> Fill migration SQL **before** `goose up`.

**Goal:** Real alerts (with ack/assign/silence) on the Alerts page via `useAlerts`.

**Spec:** [2026-12-17-step3b-alert-rules.md](../specs/2026-12-17-step3b-alert-rules.md) § Piece 3.

## Who does what

| Who | Tasks |
|-----|--------|
| **You (DIY)** | 1 migration · 2 sqlc · 3 evaluator update · 4 REST actions · 5 curl checks |
| **Agent** | 6 `alerts-api.ts` + `useAlerts` swap + typecheck · 7 docs touch-up with you |

## Todo overview

| # | Task | Owner | Done when |
|---|------|-------|-----------|
| 1 | Migration: statuses + columns + open unique index | You | goose up — **done** |
| 2 | sqlc queries regenerate | You | generate OK — **done** |
| 3 | Evaluator uses open alerts + silence expiry | You | build OK — **done** |
| 4 | List shape + acknowledge/resolve/assign/silence routes | You | curl OK — **done** |
| 5 | Curl Done-when | You | ack/silence/resolve persist — **done 2026-12-18** |
| 6 | Frontend `useAlerts` → API | Agent | typecheck + browser OK — **done 2026-12-18** |
| 7 | Docs / commit sms | Both | Piece 3 marked — **done 2026-12-18** |

---

### Task 1: Migration (you)

```bash
cd ~/projects/NexusInfra/backend/core
goose -dir migrations create alerts_ui_fields sql
```

Paste **before** `goose up`:

```sql
-- +goose Up
-- Piece 3: UI statuses + ack/assign/silence fields; one open alert per rule.
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_status_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_status_check
    CHECK (status IN ('firing', 'acknowledged', 'silenced', 'resolved'));

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_resolved_at_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_resolved_at_check CHECK (
    (status = 'resolved' AND resolved_at IS NOT NULL) OR
    (status <> 'resolved' AND resolved_at IS NULL)
);

ALTER TABLE alerts
    ADD COLUMN IF NOT EXISTS acknowledged_at  TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS acknowledged_by  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS assignee         TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS silenced_until   TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS resolved_by      TEXT NOT NULL DEFAULT '';

DROP INDEX IF EXISTS alerts_one_firing_per_rule;
CREATE UNIQUE INDEX alerts_one_open_per_rule
    ON alerts (rule_id)
    WHERE status IN ('firing', 'acknowledged', 'silenced');

-- +goose Down
DROP INDEX IF EXISTS alerts_one_open_per_rule;
CREATE UNIQUE INDEX alerts_one_firing_per_rule
    ON alerts (rule_id)
    WHERE status = 'firing';

ALTER TABLE alerts
    DROP COLUMN IF EXISTS acknowledged_at,
    DROP COLUMN IF EXISTS acknowledged_by,
    DROP COLUMN IF EXISTS assignee,
    DROP COLUMN IF EXISTS silenced_until,
    DROP COLUMN IF EXISTS resolved_by;

ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_resolved_at_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_resolved_at_check CHECK (
    (status = 'firing' AND resolved_at IS NULL) OR
    (status = 'resolved' AND resolved_at IS NOT NULL)
);
ALTER TABLE alerts DROP CONSTRAINT IF EXISTS alerts_status_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_status_check
    CHECK (status IN ('firing', 'resolved'));
```

```bash
export DATABASE_URL="$(grep -E '^DATABASE_URL=' ../../.env | cut -d= -f2-)"
goose -dir migrations postgres "$DATABASE_URL" up
```

---

### Task 2: sqlc (you)

Update `internal/db/queries/alerts.sql`:

1. Replace `GetFiringAlertByRule` with:

```sql
-- name: GetOpenAlertByRule :one
SELECT * FROM alerts
WHERE rule_id = $1 AND status IN ('firing', 'acknowledged', 'silenced');
```

2. Change `TouchFiringAlert` / `ResolveAlert` `WHERE` to allow any open status (or rename to `TouchOpenAlert` / keep resolve on open rows):

```sql
-- name: TouchOpenAlert :one
UPDATE alerts SET value = $2, updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: ResolveAlert :one
UPDATE alerts SET
    status = 'resolved',
    value = $2,
    resolved_at = now(),
    resolved_by = COALESCE(sqlc.narg('resolved_by'), resolved_by),
    silenced_until = NULL,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;
```

3. Add action updates:

```sql
-- name: AcknowledgeAlert :one
UPDATE alerts SET
    status = 'acknowledged',
    acknowledged_at = now(),
    acknowledged_by = $2,
    updated_at = now()
WHERE id = $1 AND status = 'firing'
RETURNING *;

-- name: AssignAlert :one
UPDATE alerts SET
    assignee = $2,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: SilenceAlert :one
UPDATE alerts SET
    status = 'silenced',
    silenced_until = $2,
    updated_at = now()
WHERE id = $1 AND status IN ('firing', 'acknowledged', 'silenced')
RETURNING *;

-- name: UnsilenceToFiring :one
UPDATE alerts SET
    status = 'firing',
    silenced_until = NULL,
    value = $2,
    updated_at = now()
WHERE id = $1 AND status = 'silenced'
RETURNING *;
```

4. Replace `ListAlerts` with a join for list (or keep `SELECT *` and join in Go). Prefer one query:

```sql
-- name: ListAlertsWithNames :many
SELECT a.*,
       r.name AS rule_name,
       res.name AS host_name
FROM alerts a
JOIN alert_rules r ON r.id = a.rule_id
JOIN resources res ON res.id = a.resource_id
ORDER BY a.opened_at DESC;
```

5. `GetAlert :one` by id (for actions).

```bash
sqlc generate
```

Fix `alerts_eval.go` compile errors (rename `GetFiringAlertByRule` → `GetOpenAlertByRule`, `TouchFiringAlert` → `TouchOpenAlert`).

---

### Task 3: Evaluator (you)

In `alerts_eval.go`:

- Use `GetOpenAlertByRule` / `TouchOpenAlert`.
- `maybeResolve` resolves any open row.
- If open status is `silenced` and `silenced_until` is set and `time.Now().After(silenced_until)` and still `bad` → `UnsilenceToFiring`.
- `OpenAlert` unchanged (status `firing`).

`go build ./cmd/server/`

---

### Task 4: REST (you)

Expand `alerts.go` `publicAlert` with: `ruleName`, `host`, `acknowledgedAt`, `acknowledgedBy`, `assignee`, `silencedUntil`, `resolvedBy` (pointers/empty strings as in sites style).

Routes (inside `requireAuth`):

```go
pr.Get("/api/alerts", handleListAlerts(pool))
pr.Post("/api/alerts/{id}/acknowledge", handleAcknowledgeAlert(pool))
pr.Post("/api/alerts/{id}/resolve", handleResolveAlert(pool))
pr.Post("/api/alerts/{id}/assign", handleAssignAlert(pool))
pr.Post("/api/alerts/{id}/silence", handleSilenceAlert(pool))
```

Actor: `UserFromContext` → email for `acknowledged_by` / `resolved_by`.

Assign body: `{"assignee":"ops@nexus.io"}` or `{"assignee":null}` → store `""` for null.  
Silence body: `{"hours":4}` → `silenced_until = now + 4h`.

---

### Task 5: Curl Done-when (you)

1. Restart API; log shows evaluator.
2. Ensure one enabled rule; stress VM if needed so an open alert exists.
3. `GET /api/alerts` → includes `host`, `ruleName`.
4. `POST .../acknowledge` → status `acknowledged`.
5. `POST .../silence` `{"hours":1}` → `silenced`.
6. `POST .../resolve` → `resolved`.
7. Reload list → persists.

Say **5 done** → agent starts Task 6 (frontend).

---

### Task 6: Frontend (agent)

- Add `frontend/src/lib/alerts-api.ts`
- Rewrite `useAlerts` to fetch/mutate API; keep `UseAlertsResult`
- Map API → mock `Alert` with empty `timeline`/`metric`/`runbook`/`eventId`
- `npm run typecheck`

---

### Task 7: Docs + commit

Mark Piece 3 done in PLAN / PHASE3 / STATUS. Commit messages (backend / frontend) when you ask.
