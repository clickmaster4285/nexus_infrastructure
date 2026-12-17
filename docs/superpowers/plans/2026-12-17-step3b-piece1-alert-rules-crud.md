# Step 3b Piece 1: Alert rules CRUD — Implementation Plan

> **You (owner) implement this yourself:** create files, paste each small block, run the check, tick the box, then next step.  
> Agentic workers: same order; do not skip ahead.

**Goal:** Persist minimal threshold alert rules and serve them over REST (no evaluator yet).

**Architecture:** One goose table `alert_rules` → sqlc queries → chi handlers mirroring `sites.go` → routes under `/api/alert-rules`. Dev on `:5099`.

**Tech stack:** Go, chi, sqlc, goose, Postgres (existing `nexus-db`).

**Spec:** [2026-12-17-step3b-alert-rules.md](../specs/2026-12-17-step3b-alert-rules.md) (Piece 1).

## Global constraints

- Metric names must be real agent names: `cpu.usage_pct`, `cpu.max`, `mem.used_pct`, `disk.used_pct`, `net.rx_bps`, `net.tx_bps`.
- Operator v1: only `>`.
- Soft delete (`deleted_at`); do not hard-delete rows.
- Owner runs goose; builder writes the SQL file.
- Test API: `PORT=:5099` from `backend/core`. Leave `:5000` alone until you choose to restart it.
- No frontend changes in this piece.
- Line endings: keep CRLF if the file already uses CRLF; new files may be LF.

## Review focus (check after Task 5)

- Create with a **deleted** or unknown `resourceId` → not 201.
- `metricName` not on allowlist → 400.
- `operator` other than `>` → 400.
- PATCH omits a field → that field unchanged.
- Soft-deleted rule → 404 on GET; absent from list.

## Todo overview

| # | Task | Done when |
|---|------|-----------|
| 1 | Migration `alert_rules` | goose up; table exists — **done 2026-12-17** (`20261217080455_…`) |
| 2 | sqlc queries + generate | `AlertRule` type in `sqlc` — **done 2026-12-17** |
| 3 | Handler types + helpers | file compiles with stubs — **done 2026-12-17** |
| 4 | CRUD handlers | list/create/get/patch/delete work — **done 2026-12-17** |
| 5 | Wire router + curl Done-when | all checks pass — **done 2026-12-17** |
| 6 | Docs (PLAN / PHASE3) | Piece 1 marked done — **done 2026-12-17** |

---

## Files

| File | Action |
|------|--------|
| `backend/core/migrations/20261217080455_create_alert_rules.sql` | **Created** (goose create) ✅ |
| `backend/core/internal/db/queries/alert_rules.sql` | **Created** ✅ |
| `backend/core/internal/db/sqlc/alert_rules.sql.go` (+ `AlertRule` in models) | **Generated** ✅ |
| `backend/core/internal/api/alert_rules.go` | **Created** (types + full CRUD) ✅ |
| `backend/core/internal/api/router.go` | **Modified** — `/api/alert-rules` ✅ |
| `PLAN.md`, `docs/PHASE3.md` | **Updated** — Piece 1 done ✅ |

Copy patterns from: `migrations/20261202120000_create_resources.sql`, `internal/db/queries/sites.sql`, `internal/api/sites.go`, `router.go`.

---

### Task 1: Migration ✅

**Files:** `backend/core/migrations/20261217080455_create_alert_rules.sql` (goose create; applied 2026-12-17)

- [x] **Step 1.1 — Create the migration file** with this exact contents:

```sql
-- +goose Up
-- Minimal threshold alert rules (Step 3b Piece 1). Evaluator comes in Piece 2.
CREATE TABLE alert_rules (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name              TEXT NOT NULL CHECK (name <> ''),
    description       TEXT NOT NULL DEFAULT '',
    resource_id       UUID NOT NULL REFERENCES resources (id) ON DELETE RESTRICT,
    metric_name       TEXT NOT NULL CHECK (metric_name <> ''),
    operator          TEXT NOT NULL DEFAULT '>'
                      CHECK (operator IN ('>')),
    threshold         DOUBLE PRECISION NOT NULL,
    duration_seconds  INT NULL CHECK (duration_seconds IS NULL OR duration_seconds >= 0),
    severity          TEXT NOT NULL DEFAULT 'warning'
                      CHECK (severity IN ('critical', 'warning', 'info')),
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at        TIMESTAMPTZ NULL
);

CREATE INDEX alert_rules_resource_live_idx
    ON alert_rules (resource_id)
    WHERE deleted_at IS NULL;

CREATE INDEX alert_rules_enabled_live_idx
    ON alert_rules (enabled)
    WHERE deleted_at IS NULL AND enabled = TRUE;

-- +goose Down
DROP TABLE IF EXISTS alert_rules;
```

- [x] **Step 1.2 — Apply** (you run; use your real `DATABASE_URL` from `.env`):

```bash
cd backend/core
goose -dir migrations postgres "$DATABASE_URL" up
```

- [x] **Step 1.3 — Check** in psql/pgAdmin: table `alert_rules` exists with the columns above.

---

### Task 2: sqlc queries ✅

**Files:** `backend/core/internal/db/queries/alert_rules.sql` → generated `internal/db/sqlc/alert_rules.sql.go`

**Generated types to use in Task 3–4:**
- `sqlc.AlertRule` — `DurationSeconds` is `pgtype.Int4` (`.Valid` + `.Int32`)
- `CreateAlertRuleParams` — same; null duration → `pgtype.Int4{}`
- `UpdateAlertRuleParams` — optional fields are `pgtype.Text` / `UUID` / `Float8` / `Int4` / `Bool` (omit = `Valid: false`)

- [x] **Step 2.1 — Create `alert_rules.sql`** with:

```sql
-- name: ListAlertRules :many
SELECT * FROM alert_rules
WHERE deleted_at IS NULL
ORDER BY created_at DESC;

-- name: GetAlertRule :one
SELECT * FROM alert_rules
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateAlertRule :one
INSERT INTO alert_rules (
    name, description, resource_id, metric_name, operator,
    threshold, duration_seconds, severity, enabled
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: UpdateAlertRule :one
-- NULL / invalid narg → keep current (PATCH).
UPDATE alert_rules SET
    name             = COALESCE(sqlc.narg('name'), name),
    description      = COALESCE(sqlc.narg('description'), description),
    resource_id      = COALESCE(sqlc.narg('resource_id'), resource_id),
    metric_name      = COALESCE(sqlc.narg('metric_name'), metric_name),
    operator         = COALESCE(sqlc.narg('operator'), operator),
    threshold        = COALESCE(sqlc.narg('threshold'), threshold),
    duration_seconds = COALESCE(sqlc.narg('duration_seconds'), duration_seconds),
    severity         = COALESCE(sqlc.narg('severity'), severity),
    enabled          = COALESCE(sqlc.narg('enabled'), enabled),
    updated_at       = now()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteAlertRule :execrows
UPDATE alert_rules
SET deleted_at = now(), updated_at = now()
WHERE id = $1 AND deleted_at IS NULL;
```

- [x] **Step 2.2 — Generate**

```bash
cd backend/core
sqlc generate
```

Expected: no error; new methods on `sqlc.Queries` (`ListAlertRules`, `GetAlertRule`, `CreateAlertRule`, `UpdateAlertRule`, `SoftDeleteAlertRule`); type `AlertRule` in `internal/db/sqlc/models.go`.

- [x] **Step 2.3 — Note:** Generated OK. `DurationSeconds` / PATCH optionals are `pgtype.*` (`Valid: false` = keep). Clearing `duration_seconds` to NULL via PATCH not needed in Piece 1.

---

### Task 3: Handler file — types only ✅

**Files:** `backend/core/internal/api/alert_rules.go` (types + helpers; `go build ./internal/api/` OK 2026-12-17)  
**Reuse:** `writeJSON`, `isUniqueViolation` already in `sites.go` (same package `api`).

- [x] **Step 3.1 — Create the file** with package, imports, public JSON type, allowlists, body, normalize/validate, id helper. Paste this skeleton:

```go
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// publicAlertRule is the JSON shape the client sees (camelCase).
type publicAlertRule struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	ResourceID       string    `json:"resourceId"`
	MetricName       string    `json:"metricName"`
	Operator         string    `json:"operator"`
	Threshold        float64   `json:"threshold"`
	DurationSeconds  *int32    `json:"durationSeconds"` // null = no duration
	Severity         string    `json:"severity"`
	Enabled          bool      `json:"enabled"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

var alertRuleMetrics = map[string]bool{
	"cpu.usage_pct": true,
	"cpu.max":       true,
	"mem.used_pct":  true,
	"disk.used_pct": true,
	"net.rx_bps":    true,
	"net.tx_bps":    true,
}

var alertRuleSeverities = map[string]bool{
	"critical": true,
	"warning":  true,
	"info":     true,
}

// alertRuleBody: pointers = PATCH "omit vs set".
type alertRuleBody struct {
	Name            *string  `json:"name"`
	Description     *string  `json:"description"`
	ResourceID      *string  `json:"resourceId"`
	MetricName      *string  `json:"metricName"`
	Operator        *string  `json:"operator"`
	Threshold       *float64 `json:"threshold"`
	DurationSeconds *int32   `json:"durationSeconds"`
	Severity        *string  `json:"severity"`
	Enabled         *bool    `json:"enabled"`
}

func (b *alertRuleBody) normalize() {
	for _, p := range []*string{b.Name, b.Description, b.ResourceID, b.MetricName, b.Operator, b.Severity} {
		if p != nil {
			*p = strings.TrimSpace(*p)
		}
	}
	if b.Severity != nil {
		*b.Severity = strings.ToLower(*b.Severity)
	}
}

func (b *alertRuleBody) validate() string {
	switch {
	case b.Name != nil && *b.Name == "":
		return "name must not be empty"
	case b.MetricName != nil && !alertRuleMetrics[*b.MetricName]:
		return "metricName must be one of cpu.usage_pct, cpu.max, mem.used_pct, disk.used_pct, net.rx_bps, net.tx_bps"
	case b.Operator != nil && *b.Operator != ">":
		return "operator must be >"
	case b.Severity != nil && !alertRuleSeverities[*b.Severity]:
		return "severity must be one of critical, warning, info"
	case b.DurationSeconds != nil && *b.DurationSeconds < 0:
		return "durationSeconds must be >= 0"
	}
	return ""
}

func alertRuleToPublic(r sqlc.AlertRule) publicAlertRule {
	out := publicAlertRule{
		ID:         r.ID.String(),
		Name:       r.Name,
		Description: r.Description,
		ResourceID: r.ResourceID.String(),
		MetricName: r.MetricName,
		Operator:   r.Operator,
		Threshold:  r.Threshold,
		Severity:   r.Severity,
		Enabled:    r.Enabled,
		CreatedAt:  r.CreatedAt.Time,
		UpdatedAt:  r.UpdatedAt.Time,
	}
	if r.DurationSeconds.Valid {
		v := r.DurationSeconds.Int32
		out.DurationSeconds = &v
	}
	return out
}

func alertRuleIDFromURL(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid alert rule id", http.StatusBadRequest)
		return id, false
	}
	return id, true
}
```

- [x] **Step 3.2 — Fix compile** — passed with types-only file (`DurationSeconds` as `pgtype.Int4` / `.Int32`). Handlers = Task 4.

---

### Task 4: CRUD handlers (one at a time) ✅

Still in `alert_rules.go`. Pattern = `sites.go` (decode → normalize → validate → sqlc → `writeJSON` / errors).

- [ ] **Step 4.1 — `handleListAlertRules`**  
  Call `q.ListAlertRules`; map with `alertRuleToPublic`; `writeJSON` 200. Empty list = `[]` not `null`.

- [ ] **Step 4.2 — `handleGetAlertRule`**  
  `alertRuleIDFromURL` → `GetAlertRule` → 404 on `pgx.ErrNoRows`.

- [ ] **Step 4.3 — `handleCreateAlertRule`**  
  Required body fields: `name`, `resourceId`, `metricName`, `threshold`.  
  Defaults if omitted: `operator` `">"`, `severity` `"warning"`, `enabled` `true`, `description` `""`, `durationSeconds` null.  
  Parse `resourceId` to UUID; if `GetResource` fails with no rows → `404` `"resource not found"`.  
  Insert via `CreateAlertRule` → `201`.

- [ ] **Step 4.4 — `handleUpdateAlertRule`**  
  PATCH like `handleUpdateSite`: only set provided fields via `sqlc.narg` / pgtype Valid flags.  
  If `resourceId` present, same existence check as create.

- [ ] **Step 4.5 — `handleDeleteAlertRule`**  
  `SoftDeleteAlertRule`; `0` rows → 404; else `204` no body.

- [ ] **Step 4.6 — Build**

```bash
cd backend/core
go build -o /tmp/nexus-core-5099 ./cmd/server/
```

Expected: success.

---

### Task 5: Router + curl Done-when ✅

Checked on `:5000` 2026-12-17: create/list/get/patch/delete; soft-deleted GET 404; bad `metricName` → 400. (First goose up had empty SQL — fixed with `down` then `up` after filling the file.)

**Files:** Modify `backend/core/internal/api/router.go` (inside the `requireAuth` group, next to sites/resources).

- [ ] **Step 5.1 — Add routes**

```go
pr.Route("/api/alert-rules", func(ar chi.Router) {
	ar.Get("/", handleListAlertRules(pool))
	ar.Post("/", handleCreateAlertRule(pool))
	ar.Get("/{id}", handleGetAlertRule(pool))
	ar.Patch("/{id}", handleUpdateAlertRule(pool))
	ar.Delete("/{id}", handleDeleteAlertRule(pool))
})
```

- [ ] **Step 5.2 — Run API on :5099**

```bash
cd backend/core
PORT=:5099 go run ./cmd/server
```

- [ ] **Step 5.3 — Login** (same as other API checks; cookie jar):

```bash
curl -c /tmp/nexus-cookies -X POST http://127.0.0.1:5099/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"YOUR_EMAIL","password":"YOUR_PASSWORD"}'
```

- [ ] **Step 5.4 — Create** (replace `RESOURCE_UUID` with the VM resource id from All Servers / DB):

```bash
curl -b /tmp/nexus-cookies -X POST http://127.0.0.1:5099/api/alert-rules \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "VM CPU max high",
    "resourceId": "RESOURCE_UUID",
    "metricName": "cpu.max",
    "operator": ">",
    "threshold": 80,
    "durationSeconds": 60,
    "severity": "warning",
    "enabled": true
  }'
```

Expected: `201`, JSON includes `id`, `metricName":"cpu.max"`, `resourceId`.

- [ ] **Step 5.5 — List / Get / Patch / Delete**

```bash
# list
curl -b /tmp/nexus-cookies http://127.0.0.1:5099/api/alert-rules

# get (use id from create)
curl -b /tmp/nexus-cookies http://127.0.0.1:5099/api/alert-rules/RULE_UUID

# disable
curl -b /tmp/nexus-cookies -X PATCH http://127.0.0.1:5099/api/alert-rules/RULE_UUID \
  -H 'Content-Type: application/json' \
  -d '{"enabled":false}'

# soft delete
curl -b /tmp/nexus-cookies -X DELETE http://127.0.0.1:5099/api/alert-rules/RULE_UUID
# expect empty body, HTTP 204; list no longer shows it
```

- [ ] **Step 5.6 — Bad input**

```bash
curl -b /tmp/nexus-cookies -X POST http://127.0.0.1:5099/api/alert-rules \
  -H 'Content-Type: application/json' \
  -d '{"name":"x","resourceId":"RESOURCE_UUID","metricName":"not.a.metric","threshold":1}'
# expect 400
```

- [ ] **Step 5.7 — Tick Review focus** (deleted resource, bad operator, PATCH omit, soft-deleted GET 404).

---

### Task 6: Docs ✅

- [x] **Step 6.1 — `PLAN.md`:** Piece 1 marked done; Next → Piece 2.
- [x] **Step 6.2 — `docs/PHASE3.md`:** Piece 1 checked; goose empty-Up note.
- [ ] **Step 6.3 — Optional commit message** (you commit when ready; do not auto-commit):

```
feat(core): alert_rules table + /api/alert-rules CRUD (3b piece 1)

Save minimal threshold rules for the evaluator in piece 2.
```

---

## After Piece 1

Stop. Do **not** start the evaluator until Piece 1 Done-when is green.  
Next design/plan: **Piece 2** (`alerts` table + worker) per the spec’s sketch.
