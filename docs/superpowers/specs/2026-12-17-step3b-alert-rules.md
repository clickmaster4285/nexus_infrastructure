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
| **2** | `alerts` table + evaluator + thin `GET /api/alerts` | high CPU on VM → firing; recover → resolved — **done 2026-12-18** |
| **3** | Alerts API (ack/assign/silence) + Alerts page off mocks | Browser shows real VM alerts — **done 2026-12-18** |
| **4+** | Alert Rules UI off mocks; trouble 2 s detail; incidents; notify | As in PLAN.md |

Piece 1 detail below (done). **Piece 2** detail follows after Piece 1.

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

## Piece 2 — Evaluator + `alerts` rows (approved 2026-12-17)

### What it is

A background loop in the **same** API process loads enabled rules, reads the latest matching metric, and opens or resolves rows in `alerts`. Thin `GET /api/alerts` so curl can prove it without the mock UI.

### `alerts` columns (v1)

| DB column | JSON | Notes |
|-----------|------|--------|
| `id` | `id` | UUID |
| `rule_id` | `ruleId` | FK → `alert_rules(id)` |
| `resource_id` | `resourceId` | Denormalized from the rule (easy list/filter) |
| `status` | `status` | `firing` \| `resolved` |
| `severity` | `severity` | Copied from the rule at open time |
| `metric_name` | `metricName` | Copied from the rule |
| `threshold` | `threshold` | Copied from the rule |
| `value` | `value` | Last observed metric value |
| `opened_at` | `openedAt` | When it became firing |
| `resolved_at` | `resolvedAt` | Null while firing |
| `updated_at` | `updatedAt` | Last evaluator touch |

**Dedupe:** unique partial index — at most one row with `status = 'firing'` per `rule_id` (a rule already targets one resource).

### Evaluator behaviour

- Started from `main` as a goroutine (with context cancel on process exit).
- Tick every **15 s** (same ballpark as stored samples; optional env later).
- Each tick: `ListEnabledAlertRules` → for each rule, latest point for `(resource_id, metric_name)` from `metric_points` (only points newer than ~15 minutes). `device=''` means any device: prefer an empty-device series (cpu/mem), else the **highest** value among labeled series (disk mounts / net ifaces) — fixed 2026-12-18 so `disk.used_pct` / `net.*` rules can fire.
- Condition v1: `value > threshold` only (`operator` is always `>` today).
- **`duration_seconds`:**
  - `NULL` → open on first bad tick.
  - `N` → in-memory `firstBadAt[ruleID]`; open only once `now - firstBadAt >= N` seconds of continuous bad ticks; clear the timer when a good tick arrives.
- Bad + no firing row → `INSERT` firing.
- Bad + already firing → update `value`, `updated_at`.
- Good + firing → set `resolved`, `resolved_at`, `value`, `updated_at`.
- Missing / stale metric → treat as **not bad** (do not open; if firing, leave firing until a good reading resolves — or resolve on stale after 15 min; v1: leave firing if no recent point).

### REST (Piece 2 only)

| Method | Path | Behavior |
|--------|------|----------|
| `GET` | `/api/alerts` | List alerts, newest `opened_at` first (firing + resolved). Optional later: `?status=firing` |

No ack / assign / silence in Piece 2.

### Non-goals (Piece 2)

- Frontend / mock swap (Piece 3)
- Updating `resources.status`
- Notifications, incidents, audit
- 2 s trouble detail storage
- Evaluating soft-deleted or `enabled = false` rules

### Anti-goals

- Opening a second firing alert for the same rule
- Spamming a new row every tick while still bad
- Blocking the HTTP server on a slow evaluate (keep the tick work short; log errors and continue)

### Done when (Piece 2) — ✅ 2026-12-18

1. Migration applied; `\d alerts` OK.
2. Recreate enabled rule on VM resource (`cpu.max` > e.g. 50, `durationSeconds` null or 30).
3. Stress VM → within ~30–45 s, `GET /api/alerts` shows `status: firing` with a sensible `value`.
4. Stop stress → later tick shows that alert `resolved` (or a new list entry resolved).
5. Docs: Piece 2 marked done; next = Piece 3.

Checked on `:5000`: rule `cpu.max` > 50 → firing (`value` ~50.4) → resolved (`value` ~0.25). Duplicate same-name rule cleaned up (one enabled rule left).

---

## Piece 3 — Alerts API + Alerts page (approved 2026-12-18)

**Split:** owner DIY **backend**; agent implements **frontend** after backend Done-when.

### What it is

Extend stored alerts so the Alerts UI statuses/actions work, expose them over REST, then swap `useAlerts` off `SAMPLE_ALERTS`. Alert Rules page stays on mocks until a later mini-piece.

### Schema changes (from Piece 2)

`status` becomes: `firing` | `acknowledged` | `silenced` | `resolved`.

Add columns:

| Column | Notes |
|--------|--------|
| `acknowledged_at` / `acknowledged_by` | Set on ack |
| `assignee` | Email string or null |
| `silenced_until` | Null unless silenced |
| `resolved_by` | Null if evaluator resolved; email if human |

**Dedupe index change:** at most one **open** alert per rule — `WHERE status IN ('firing','acknowledged','silenced')` (replace the old `status = 'firing'` unique index).

`resolved_at` null iff status ≠ `resolved`.

### Evaluator updates

- Treat open = not resolved (find/touch/resolve the open row, not only `firing`).
- Metric recovered → resolve open alert (any of firing/acked/silenced).
- Still bad + open silenced + `silenced_until` in the past → set status back to `firing`, clear `silenced_until`.
- Still bad + no open row → open as `firing` (unchanged).
- Do **not** open a second row while one is acknowledged/silenced.

### REST

| Method | Path | Behavior |
|--------|------|----------|
| `GET` | `/api/alerts` | List newest first; include `ruleName`, `host` (resource name), ack/assignee/silence fields |
| `POST` | `/api/alerts/{id}/acknowledge` | firing → acknowledged |
| `POST` | `/api/alerts/{id}/resolve` | open → resolved (`resolved_by` = current user email) |
| `POST` | `/api/alerts/{id}/assign` | body `{ "assignee": "email" \| null }` |
| `POST` | `/api/alerts/{id}/silence` | body `{ "hours": N }` → silenced + `silenced_until` |

Auth: same session cookie; actor = logged-in user email from session.

**List JSON** (camelCase) — enough for the UI mapper; omit mock-only fluff (`runbook`, `eventId`, `metric`, `timeline` → frontend fills `[]` / `""`).

### Frontend (agent)

- `frontend/src/lib/alerts-api.ts` (like `resources-api.ts`)
- Swap `useAlerts` `load` + actions to API; keep `UseAlertsResult` shape
- Map API → `Alert` type with empty timeline/metric/runbook
- `npm run typecheck` must pass

### Non-goals (Piece 3)

- Alert Rules page / `useAlertRules` swap
- Timeline persistence / notes API
- Live alert stream
- Incidents / notifications

### Done when — ✅ 2026-12-18

1. Migration applied; open-alert unique index in place.
2. Curl: list shows real alerts with host/ruleName; ack → acknowledged; silence → silenced; resolve → resolved.
3. Stress VM → firing appears on **Alerts page** in the browser (not mocks).
4. Ack from UI persists after reload.
5. Docs marked; next = rules UI or Piece 4.

Browser check: Alerts shows TESTING SERVER / VM CPU max high (resolved count matches API). Alert Rules page still mock (25 rules) — out of Piece 3 scope.

---

## Later pieces (sketch)

**Piece 3b:** Alert Rules page off mocks (`useAlertRules` → `/api/alert-rules`) — [plan](../plans/2026-12-18-step3b-alert-rules-ui.md) (approach A).

**Piece 4:** Trouble window: agent stores 2 s samples while rule breached, hard cap — [task](../plans/2026-12-18-step3b-piece4-trouble-detail.md) (approach A/B/C TBD).
