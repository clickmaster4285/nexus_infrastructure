# Step 3b: Incidents API (thin v1) — Implementation Plan

> **You (owner) implement DIY:** create/edit files, paste each block, run the check, tick, next step.  
> Agent helps if stuck. Same style as Piece 1 (alert rules) / Piece 4.

**Goal:** Persist incidents; serve REST; swap `useIncidents` off mocks; create an incident from a real alert.

**Architecture:** goose tables → sqlc → chi handlers (mirror alerts) → `lib/incidents-api.ts` + hook swap → Alerts “Create incident”.

**Tech stack:** Go, chi, sqlc, goose, Postgres; Next frontend (existing `api` client).

**Spec:** [2026-12-19-step3b-incidents-api.md](../specs/2026-12-19-step3b-incidents-api.md) (approved 2026-12-19, approach A).

## Global constraints

- Cookie auth routes under `/api/incidents` (same `requireAuth` group as alerts).
- Linked alerts must be real `alerts.id` UUIDs (no `ALT-*`).
- Postmortem / action items / notify: **not** persisted in v1 — UI stubs or no-op with clear comment.
- Keep frontend `Incident` type; map API → type in the hook (default empty postmortem).
- Line endings: keep CRLF if the file already uses CRLF.
- Test API on `:5099` optional; `:5000` after you restart core.
- Before commit: `cd frontend && npm run typecheck`.

## Review focus

- Create with unknown `linkedAlertIds` → 400, no partial incident.
- Empty title → 400.
- Resolve → `status=Resolved`, `resolved_at` set, timeline row.
- Soft: deleting an alert removes join rows (CASCADE); incident stays.
- Incidents list empty after goose up until first create (no 30-row mock seed).

## Todo overview

| # | Task | Done when |
|---|------|-----------|
| 1 | Migration | ✅ |
| 2 | sqlc queries + generate | ✅ |
| 3 | Core handlers + router | ✅ |
| 4 | Frontend API + `useIncidents` swap | ✅ |
| 5 | Create-from-alert on Alerts UI | ✅ |
| 6 | Docs + commit | ✅ |

---

## Files

| File | Action |
|------|--------|
| `backend/core/migrations/<ts>_create_incidents.sql` | Create (goose) |
| `backend/core/internal/db/queries/incidents.sql` | Create |
| sqlc generated | `sqlc generate` |
| `backend/core/internal/api/incidents.go` | Create |
| `backend/core/internal/api/router.go` | Wire routes |
| `frontend/src/lib/incidents-api.ts` | Create |
| `frontend/src/hooks/useIncidents.ts` | Swap to API |
| `frontend/src/components/incidents/declare-incident.tsx` | Link real alerts |
| `frontend/src/components/alerts/*` | Create incident action |
| `PLAN.md`, `docs/PHASE3.md`, `docs/STATUS.md` | Mark done |

Copy patterns from: alert_rules migration, `alerts.sql` / `alerts.go`, `alerts-api.ts`, `useAlerts.ts`.

---

### Task 1: Migration

- [ ] **Step 1.1 — Create migration**

```bash
cd backend/core
goose -dir migrations create create_incidents sql
```

Paste into the new file:

```sql
-- +goose Up
-- Incidents thin v1 (Step 3b). Postmortem later.
CREATE TABLE incidents (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title               TEXT NOT NULL CHECK (title <> ''),
    severity            TEXT NOT NULL
                        CHECK (severity IN ('SEV1', 'SEV2', 'SEV3', 'SEV4')),
    status              TEXT NOT NULL DEFAULT 'Investigating'
                        CHECK (status IN ('Investigating', 'Identified', 'Monitoring', 'Resolved')),
    commander           TEXT NOT NULL DEFAULT '',
    assignee            TEXT NULL,
    team                TEXT NOT NULL DEFAULT '',
    impact              TEXT NOT NULL DEFAULT '',
    root_cause          TEXT NOT NULL DEFAULT '',
    affected_services   TEXT[] NOT NULL DEFAULT '{}',
    affected_hosts      TEXT[] NOT NULL DEFAULT '{}',
    tags                TEXT[] NOT NULL DEFAULT '{}',
    started_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at     TIMESTAMPTZ NULL,
    resolved_at         TIMESTAMPTZ NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT incidents_resolved_check CHECK (
        (status = 'Resolved' AND resolved_at IS NOT NULL) OR
        (status <> 'Resolved' AND resolved_at IS NULL)
    )
);

CREATE INDEX incidents_started_at_idx ON incidents (started_at DESC);
CREATE INDEX incidents_status_idx ON incidents (status);

CREATE TABLE incident_alerts (
    incident_id UUID NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    alert_id    UUID NOT NULL REFERENCES alerts (id) ON DELETE CASCADE,
    PRIMARY KEY (incident_id, alert_id)
);

CREATE INDEX incident_alerts_alert_idx ON incident_alerts (alert_id);

CREATE TABLE incident_timeline_entries (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    type        TEXT NOT NULL
                CHECK (type IN ('created', 'acknowledged', 'update', 'escalated', 'resolved', 'status_changed')),
    author      TEXT NOT NULL DEFAULT '',
    text        TEXT NOT NULL DEFAULT ''
);

CREATE INDEX incident_timeline_incident_idx
    ON incident_timeline_entries (incident_id, at);

-- +goose Down
DROP TABLE IF EXISTS incident_timeline_entries;
DROP TABLE IF EXISTS incident_alerts;
DROP TABLE IF EXISTS incidents;
```

- [ ] **Step 1.2 — Apply**

```bash
# from repo root, with DATABASE_URL from .env
goose -dir backend/core/migrations postgres "$DATABASE_URL" up
```

- [ ] **Step 1.3 — Check** `\d incidents` / `\d incident_alerts` in psql.

---

### Task 2: sqlc

- [ ] **Step 2.1 — Create** `backend/core/internal/db/queries/incidents.sql`

Include at least:

- `CreateIncident` `:one` INSERT … RETURNING *
- `GetIncident` `:one`
- `ListIncidents` `:many` ORDER BY started_at DESC (optional status filter via sqlc.narg or two queries)
- `UpdateIncident` `:one` PATCH fields (status, severity, assignee, commander, impact, team, acknowledged_at, resolved_at, updated_at)
- `LinkIncidentAlert` `:exec` INSERT into incident_alerts
- `ListIncidentAlertIDs` `:many` by incident_id
- `ListAlertIDsForIncidents` or per-incident fetch in handler loop (v1: N+1 OK for small lists)
- `InsertTimelineEntry` `:one`
- `ListTimelineEntries` `:many` by incident_id ORDER BY at
- `CountAlertsByIDs` `:one` — `SELECT count(*) FROM alerts WHERE id = ANY($1::uuid[])` for create validation

- [ ] **Step 2.2 — Generate**

```bash
cd backend/core && sqlc generate
```

- [ ] **Step 2.3 — Check** `go build ./...`

---

### Task 3: Handlers + router

- [ ] **Step 3.1 — Create** `backend/core/internal/api/incidents.go`

`publicIncident` JSON (camelCase): id, title, severity, status, commander, assignee, team, impact, rootCause, affectedServices, affectedHosts, tags, linkedAlertIds, startedAt, acknowledgedAt, resolvedAt, timeline[], createdAt, updatedAt.

Handlers:

| Route | Behaviour |
|-------|-----------|
| `GET /api/incidents` | List; attach linkedAlertIds (+ timeline empty or omit on list — prefer **omit heavy timeline on list**, load on get) |
| `GET /api/incidents/{id}` | Detail + timeline + linkedAlertIds |
| `POST /api/incidents` | Body: title, severity, optional commander/assignee/team/impact/services/hosts/tags/linkedAlertIds. Validate alerts exist (count == len). Insert incident + links + timeline `created`. |
| `PATCH /api/incidents/{id}` | Partial: status, severity, assignee, commander, impact, team, rootCause. If status → Resolved set resolved_at; if ack-like set acknowledged_at. Append timeline. |

Author for timeline: request user display name if available, else `"system"` / session email (match alerts ack pattern).

- [ ] **Step 3.2 — Wire** in `router.go` inside protected group:

```go
pr.Route("/api/incidents", func(ir chi.Router) {
    ir.Get("/", handleListIncidents(pool))
    ir.Post("/", handleCreateIncident(pool))
    ir.Get("/{id}", handleGetIncident(pool))
    ir.Patch("/{id}", handlePatchIncident(pool))
})
```

- [ ] **Step 3.3 — Check** restart core; curl with session cookie:

```bash
# create
curl -sS -b cookies.txt -H 'Content-Type: application/json' \
  -d '{"title":"Disk high test","severity":"SEV3","linkedAlertIds":["<ALERT_UUID>"]}' \
  http://192.168.88.36:5000/api/incidents

# list / get / patch resolve
```

---

### Task 4: Frontend API + hook

- [ ] **Step 4.1 — Create** `frontend/src/lib/incidents-api.ts`  
  Types + `listIncidents`, `getIncident`, `createIncident`, `patchIncident` via `api` from `@/lib/api`.

- [ ] **Step 4.2 — Map** API → `Incident` in hook (or mapper file):  
  `postmortem: { status: "None", summary: "", rootCause: "", impact: "", actionItems: [] }`.  
  Timeline types: map unknown → `"update"` if needed.

- [ ] **Step 4.3 — Rewrite** `useIncidents` to call API (mirror `useAlerts`: load on mount, mutations await + reload or optimistic).  
  `declareIncident` → `createIncident` → return id.  
  `toggleActionItem` / `startPostmortem` / `restore`: no-op or local-only with comment “v1 no API”.  
  Prefer: postmortem actions no-op; restore can reload from server after undo if you keep snapshots of API fields only.

- [ ] **Step 4.4 — Declare form**  
  Replace `SAMPLE_ALERTS` picker with `listAlerts()` (firing/acked preferred).

- [ ] **Step 4.5 — Check** `npm run typecheck`; open Incidents — empty or new rows from curl; Declare creates durable row.

---

### Task 5: Create from alert

- [ ] **Step 5.1 — Alerts UI**  
  On row menu and/or detail: **Create incident** →  
  `createIncident({ title: ruleName or alert title, severity: map critical→SEV1 / warning→SEV2 / info→SEV4, linkedAlertIds: [id], affectedHosts: [host], … })` → `router.push(/operations/incidents/${id})`.

Severity map (proposal): critical→SEV1, warning→SEV2, info→SEV4.

- [ ] **Step 5.2 — Done-when**  
  Firing TESTING SERVER alert → Create incident → detail shows linked alert → refresh → still there → Resolve → DB `Resolved`.

---

### Task 6: Docs + commit

- [ ] Mark Incidents done in `PLAN.md`, `docs/PHASE3.md`, `docs/STATUS.md`; tick this plan.
- [ ] Commit sms example:

```
feat(core,frontend): incidents API and create-from-alert (3b)

Persist thin incidents with linked alerts; Incidents page and Declare
use the API; Alerts can escalate to an incident.
```

---

**Start here:** Task 1 Step 1.1 (`goose create create_incidents sql`).
