# Step 3b: Alert rules → alerts (design)

Date: 2026-12-17 · Branch: `change26/11` · Comes after live connections **4b** (`cpu.max`).  
Approach: **A — minimal threshold only** (owner chose 2026-12-17).

## Why

Phase 3 done-when: *a real host reporting high CPU fires an alert*.  
Today: metrics are real; Alerts / Alert Rules pages are **mocks**. There is no `alert_rules` table, no evaluator, no alerts API.

## Goal (whole Step 3b)

1. Save **threshold** rules in Postgres.
2. An **evaluator** compares latest metrics to enabled rules and opens/clears alert rows (dedupe).
3. Alerts API + swap frontend hooks off mocks.
4. (Designed with 3b, built when ready) store **2 s detail** during trouble, with a hard limit — see [live-connections design](2026-12-07-live-connections-design.md) “Later, with Step 3b alerts”.

Incidents, audit, email/webhook stay later checklist items in [PLAN.md](../../../PLAN.md); not required for Piece 1.

## Pieces (build one at a time)

| Piece | What | Done when |
|------|------|-----------|
| **1** | `alert_rules` table + REST CRUD | curl create/list/get/patch/delete; rule stored in DB — **done 2026-12-17** (checked on `:5000`) |
| **2** | `alerts` table + evaluator worker | high CPU on VM opens a firing alert row |
| **3** | Alerts API + frontend `useAlerts` / rules list | Alerts page shows the real firing alert |
| **4+** | Trouble 2 s detail, incidents, audit, notify | As in PLAN.md |

This doc’s detail below is **Piece 1 only**. Pieces 2+ get their own short design when Piece 1 is done.

---

## Piece 1 — Minimal threshold rules (CRUD only)

### What it is

One rule type: **threshold**.  
Example: “On resource X, if `cpu.max` **>** **80** for **60** seconds → **warning**.”

No evaluator yet — Piece 1 only **saves and serves** rules.

### Rule fields (v1)

| DB column | JSON | Notes |
|-----------|------|--------|
| `id` | `id` | UUID |
| `name` | `name` | Required, non-empty |
| `description` | `description` | Optional, default `""` |
| `resource_id` | `resourceId` | Required; FK → `resources(id)`. **Resource only** (no site-wide rules yet) |
| `metric_name` | `metricName` | Required; allowlist below |
| `operator` | `operator` | v1: only `>` |
| `threshold` | `threshold` | `double precision`, required |
| `duration_seconds` | `durationSeconds` | `INT NULL` — `null` = fire on first breach (Piece 2); `60` = must stay bad 60 s |
| `severity` | `severity` | `critical` \| `warning` \| `info` |
| `enabled` | `enabled` | boolean, default `true` |
| `created_at` / `updated_at` | camelCase | |
| `deleted_at` | (omitted when null) | Soft delete like sites |

**Metric allowlist (Piece 1 validate on write):**  
`cpu.usage_pct`, `cpu.max`, `mem.used_pct`, `disk.used_pct`, `net.rx_bps`, `net.tx_bps`  
(same names the agent already sends / charts already use.)

**Not in v1 (ignore mock UI):** anomaly, composite, Slack/email channels, fire history, audit drawer, targetType, notifications.

### REST (mirror sites/resources)

All behind `requireAuth` (cookie session).

| Method | Path | Behavior |
|--------|------|----------|
| `GET` | `/api/alert-rules` | List live rules (`deleted_at IS NULL`), newest first |
| `POST` | `/api/alert-rules` | Create → `201` |
| `GET` | `/api/alert-rules/{id}` | One rule → `404` if missing/deleted |
| `PATCH` | `/api/alert-rules/{id}` | Partial update (pointers / COALESCE like sites) |
| `DELETE` | `/api/alert-rules/{id}` | Soft delete → `204` |

Optional query later (not Piece 1): `?resourceId=`.

### Stack / process (same as Phase 3a)

- goose migration (owner runs `goose up`)
- sqlc queries + `sqlc generate`
- chi handlers in `backend/core/internal/api/`
- Dev API on **`:5099`**; do not touch owner `:5000` until they restart
- No repo tests; **Done when** = curl checks below
- Frontend **not** wired in Piece 1 (still mocks)

### Non-goals (Piece 1)

- Evaluator / firing alerts
- Updating resource `status` from rules
- Site-scoped or tag-scoped rules
- Matching the full mock `AlertRule` TypeScript shape
- Notifications

### Anti-goals

- Accepting unknown `metricName` or operators other than `>`
- Creating a rule for a missing / soft-deleted resource
- Hard-deleting rules (lose history for Piece 2 dedupe later)
- Changing agent or Timescale schema

### Done when (Piece 1) — ✅ 2026-12-17

1. Migration applied; `\d alert_rules` shows the columns above.
2. Logged-in curl (owner used `:5000`): create a rule for the VM’s `resourceId` → `201` with camelCase JSON.
3. List returns it; get by id works; patch `enabled: false` works; delete → gone from list, row has `deleted_at`.
4. Bad body (empty name, bad metric, missing resource) → `400` / `404` as appropriate.
5. `PLAN.md` / `PHASE3.md` note Piece 1 done; Piece 2 is next.

---

## Later pieces (sketch only — redesign when starting)

**Piece 2:** `alerts` table + in-process ticker (or small goroutine from `main`) that loads enabled rules, reads latest `metric_points` (or 1m roll-up), opens/resolves alerts with dedupe key `(rule_id, resource_id)`.

**Piece 3:** REST for alerts + swap `useAlerts` / alert-rules UI to API (thin mapping; mock extras stay empty or hidden).

**Piece 4:** Trouble window: agent stores 2 s samples while rule breached, hard cap (e.g. ≤ 30 min of 2 s detail per hour).
