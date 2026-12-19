# Step 3b: Incidents API (thin v1) — design

**Status:** built 2026-12-19  
**Approach:** **A** — thin API + swap `useIncidents` + create-from-alert  
**Plan:** [2026-12-19-step3b-incidents-api.md](../plans/2026-12-19-step3b-incidents-api.md)  
**Date:** 2026-12-19

## Intent

Operators escalate a **real alert** into an **incident** that is stored on the server and survives refresh. The Incidents pages stop using the in-memory mock store.

## Approaches considered

| | Idea | Tradeoff |
|---|------|----------|
| **A ✅** | Core fields + list/get/create/patch + link alerts + Alerts “Create incident” | UI may hide or stub postmortem / action items until a later piece |
| B | Full mock parity first | Slow; delays the escalate path |
| C | Create-from-alert API only; leave Incidents page on mocks | Half-wired; confusing |

## Goals

1. `incidents` in Postgres; REST under `/api/incidents`.
2. `useIncidents` loads/mutates via API (same return shape where practical).
3. From Alerts UI: **Create incident** → new incident linked to that alert UUID.
4. Declare Incident form creates via API; optional link to existing real alerts.
5. Ack / resolve / assign / change status persist.

## Non-goals (v1)

- Postmortem draft/publish persistence (UI can show empty / disabled).
- Action-item toggles, notify channels, escalation ladders.
- Auto-create incident when an alert fires.
- Audit log / email (later PLAN items).
- Live push for the incidents list (same one-shot + reload as alerts today).
- Keeping the 30 mock seed incidents (start empty or tiny optional seed).

## Anti-goals

- Fake `ALT-*` ids still appearing as “linked alerts.”
- Incidents page looking live while still writing only to browser memory.

## Data model (v1)

`incidents`:

| Column | Notes |
|--------|--------|
| `id` | UUID PK |
| `title` | text, required |
| `severity` | `SEV1`…`SEV4` |
| `status` | `Investigating` \| `Identified` \| `Monitoring` \| `Resolved` |
| `commander` | text (display name for now; no users FK yet) |
| `assignee` | text nullable |
| `team` | text |
| `impact` | text |
| `root_cause` | text default '' |
| `affected_services` | `text[]` default `{}` |
| `affected_hosts` | `text[]` default `{}` |
| `tags` | `text[]` default `{}` |
| `started_at` | timestamptz default now() |
| `acknowledged_at` | timestamptz null |
| `resolved_at` | timestamptz null |
| `created_at` / `updated_at` | timestamptz |

`incident_alerts` (many-to-many):

| Column | Notes |
|--------|--------|
| `incident_id` | FK → incidents ON DELETE CASCADE |
| `alert_id` | FK → alerts ON DELETE CASCADE |
| PK | `(incident_id, alert_id)` |

`incident_timeline_entries` (append-only):

| Column | Notes |
|--------|--------|
| `id` | UUID |
| `incident_id` | FK CASCADE |
| `at` | timestamptz |
| `type` | `created` \| `acknowledged` \| `update` \| `escalated` \| `resolved` \| `status_changed` … |
| `author` | text |
| `text` | text |

On create: one `created` timeline row. Status/ack/resolve patches append a row.

**API mapping:** frontend keeps `linkedAlertIds: string[]`; server joins `incident_alerts`. Postmortem in the TS type stays a **client default** (`None` / empty) until a later piece — not stored in v1.

## HTTP (cookie auth, same as alerts)

| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/api/incidents` | List (newest first); optional `?status=` |
| `GET` | `/api/incidents/{id}` | Detail + timeline + linked alert ids |
| `POST` | `/api/incidents` | Create (`title`, `severity`, optional links, commander, …) |
| `PATCH` | `/api/incidents/{id}` | Update status / assignee / severity / impact / ack / resolve helpers |

Create-from-alert: `POST` with `linkedAlertIds: [alertId]` and a default title from the alert name (UI or server fill).

Validate linked alert ids exist. Reject empty title.

## Frontend

1. `lib/incidents-api.ts` + swap `useIncidents` fetch/mutations (mirror `useAlerts`).
2. Declare form: load real alerts for “link existing” (from `/api/alerts`), not `SAMPLE_ALERTS`.
3. Alerts dashboard/detail: **Create incident** → `POST` → navigate to `/operations/incidents/{id}`.
4. Soften or hide postmortem/action-item writes that have no API yet (no silent fake success).

## Done when

1. `goose up` creates tables; curl create/list/get/patch works.
2. Incidents page shows API data after refresh.
3. From a **firing** TESTING SERVER alert → Create incident → incident detail shows that alert linked → still there after reload.
4. Resolve incident via UI → status `Resolved` in DB.
5. `PLAN.md` / `PHASE3` / `STATUS` updated when shipping.

## Build order (plan later)

1. Migration + sqlc queries  
2. Core handlers + wire routes  
3. Frontend API + hook swap  
4. Create-from-alert on Alerts UI  
5. Docs + commit  

---

**Built** 2026-12-19. Implementation: [plan](../plans/2026-12-19-step3b-incidents-api.md).
