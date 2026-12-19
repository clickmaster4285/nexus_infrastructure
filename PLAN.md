# PLAN

_Last updated: 2026-12-02_

## Where we are

The UI prototype (64 routes) still runs mostly on mock data, but login, Server Sites, Site Detail, All Servers, Network Devices and resource detail now use the Go API (`backend/core`), and a real host agent (`backend/agent`) reports live metrics into TimescaleDB. Details: [docs/STATUS.md](docs/STATUS.md) · Phase 2: [docs/PHASE2.md](docs/PHASE2.md) · Phase 3a: [docs/PHASE3.md](docs/PHASE3.md).

## Goal

Turn the prototype into a working product **one vertical slice at a time**, without rewriting the UI. The frontend hooks are already built to swap mock loaders for real API calls.

## Backend stack – decided: Go core + Python services

```
                 ┌──────────────── Next.js frontend ────────────────┐
                 │  hooks → fetch("/api/...") (same return shapes)   │
                 └──────────────────────┬───────────────────────────┘
                                        │ REST (OpenAPI)
┌───────────────────────────── Go core (single static binary) ─────────────────────────────┐
│ API server · auth/RBAC · audit log · site & device inventory · scheduler / job queue      │
│ concurrent health checks & polling · alert evaluator · mass config pushes                 │
└───────────────┬──────────────────────────────────────────────┬───────────────────────────┘
                │ gRPC (versioned protobuf)                     │ NATS (async jobs)
┌───────────────┴──────────── Python services (stateless, containerised) ──────────────────┐
│ network device adapters (Netmiko / NAPALM / Scrapli) · SNMP collectors · config parsers   │
└──────────────────────────────────────────────────────────────────────────────────────────┘
```

**Guardrails**
1. Python services are small, stateless, one job each, containerised with health checks.
2. Contracts are versioned: protobuf for Go↔Python, OpenAPI for Go↔frontend (generate TS types from it).
3. Go must handle Python downtime gracefully (retry / degrade / raise an alert).
4. Never shell out from Go to Python scripts on the hot path.
5. If Python grows past ~60% of the backend, revisit the split.

**Decided (2026-11-27)**

| Area | Choice |
|---|---|
| Database | PostgreSQL + TimescaleDB (app data + metrics in one DB) |
| Go stack | `chi` router · `sqlc` (typed Go from SQL) · `goose` migrations |
| Auth | Email + password (argon2id/bcrypt), server-side sessions in HTTP-only cookies; OIDC-ready design |
| Queue | NATS JetStream (when async jobs arrive) |
| Repo layout | `backend/core` (Go), `backend/adapters/<name>` (Python), `proto/` (shared contracts) |

---|---|
| Database | PostgreSQL + TimescaleDB (relational + metrics in one DB) |
| Go HTTP stack | `chi` or `echo` + `sqlc` for typed SQL + `goose` migrations |
| Auth | Local email/password first, OIDC-compatible design (Keycloak / Entra later) |
| Queue | NATS (JetStream) – light, Go-native, fits per-site deployment |
| Repo layout | `backend/core` (Go), `backend/adapters/<name>` (Python), `proto/` (shared contracts) |

---

## Phase 0 – Update frontend packages ✅ (2026-11-27)

- [x] Next 15 → 16, TypeScript 5 → 7, Recharts 2 → 3, lucide 0.x → 1.x, tailwind-merge 2 → 3, React 19.3
- [x] Fix breaking changes; typecheck, build and all routes verified. Details in [docs/STATUS.md](docs/STATUS.md).

## Phase 1 – Clean up the frontend ✅ (2026-11-27)

- [x] Fix the hydration mismatch (React #418): cause was the clock-based "Last updated" label (build-time HTML vs browser time); fixed once in `PageMeta` with `suppressHydrationWarning`
- [x] Consolidate icon libraries: lucide-react (UI), react-icons (brands), country-flag-icons (flags); removed simple-icons + FontAwesome
- [x] Add a root `.gitignore` (env files, editor/OS files, `.remember/`, future Go/Python build output)
- [x] Remove the legacy `data-centers-and-locations` route and its duplicate dashboard (no redirect; nothing linked to it)
- [x] Merge the StatCard duplicate → `components/ui/stat-card.tsx`
- [x] Move root dashboards into `components/audit-logs/` and `components/security-overview/`
- [x] Move dashboards out of `app/` into `components/incidents/` and `components/runbooks/` (`app/` now holds routes only)
- [x] Move `mocks/use*.ts` hooks into `src/hooks/`
- [x] Rename 30 PascalCase component files to kebab-case (`git mv`, history kept)
- [x] Fixed `<a>`→`<Link>` for internal links, removed `any` types, escaped JSX entities
- [x] ~~ESLint, Vitest tests, CI workflow~~ – added then **removed on purpose** (keep plain TypeScript 7; no CI/testing for now)

**Done:** typecheck and build pass; no duplicate routes or primitives.

## Phase 1.5 – Follow-ups (can run alongside Phase 2)

- [ ] (Later, when wanted) Re-add linting, unit tests and CI. Note: ESLint TS rules need the TS 6 API until typescript-eslint supports TS 7.1+
- [ ] Remove ~400 unused imports/variables
- [ ] Single typed `EChart` wrapper; migrate remaining Recharts charts to ECharts (one chart library)
- [ ] Replace inline `style={{}}` bar widths where Tailwind can express them

## Phase 2 – Backend foundation

Ordered plan (auth first, then resources): **[docs/PHASE2.md](docs/PHASE2.md)**.

- [x] Scaffold `backend/core` (Go module), `.env.example`, Docker Compose with Postgres/TimescaleDB (NATS later)
- [x] Auth API: register/login/logout/me, bcrypt, session cookie, `requireAuth`
- [x] **Step 1:** Connect existing login UI to auth API + `proxy.ts` / CORS (identity working in the browser)
- [x] **Step 2:** sites (2a) and `resources` (2b) schema + seed + full CRUD API (`/api/sites`, `/api/resources`, soft delete, approve)
- [x] **Step 3:** All Servers, Network Devices, Site Detail and resource detail (`/infrastructure/resources/:id`) fetch from the API (other pages still on mocks; old mock Server Details route kept)
- [ ] Database schema continued: organizations, roles, audit_events (as needed)
- [ ] Typed API client in `frontend/src/lib/api.ts` with a standard error envelope
- [ ] OpenAPI spec; generate TS types (can follow Step 3)
- [ ] `proto/` + first Python adapter stub (later)
- [ ] Full seed script for remaining mock domains (later)

**Done when:** a user can log in (real session) and the All Servers + Server Details pages load from the API.

## Phase 3 – First vertical slice: server → metrics → alert → incident

**Step 3a – host agent + metrics:** [docs/PHASE3.md](docs/PHASE3.md) (built 2026-12-02; Step G passed on VM 2026-12-07)

- [x] `GET /api/resources`, `/api/resources/:id`
- [x] TimescaleDB on: `metric_points` hypertable + 1m/1h roll-ups + retention
- [x] Agent API `/agent/v1/enroll`, `/metrics`, `/inventory` (per-agent keys) + query `GET /api/resources/:id/metrics?names&from&to` and `/metrics/latest`
- [x] Host agent `nexus-agent` (Go, `backend/agent`) + Install Agent dialog + charts + "Agent offline" badge
- [x] Step 3a-G: installed on VM `testserver`, all 8 "Done when" checks pass (2026-12-07)

**Live connections (before 3b):** [design](docs/superpowers/specs/2026-12-07-live-connections-design.md) (approved 2026-12-09)

- [x] 1 No duplicate metric points (unique index + skip on conflict; 25 h window) — done 2026-12-09
- [x] 2 Agent disk buffer (24 h / 50 MB, JSON lines) — done 2026-12-10, agent 0.1.2
- [x] 3 Agent ↔ API on a gRPC stream (Connect) — done 2026-12-12, agent 0.2.1, REST agent routes removed, VM checks pass
- [x] 4 Browser live metrics stream (Connect server-streaming); 2 s live-only sampling while watched on the 1h chart, never stored; read-only update-rate label — done 2026-12-15, agent 0.3.0, VM Done-when pass ([plan](docs/superpowers/plans/2026-12-12-live-connections-step4-browser-live.md))
- [x] 4b `cpu.max` per 15 s so short spikes keep their full height in history (+~4 % rows) — done 2026-12-17, agent 0.4.0, VM checked ([plan](docs/superpowers/plans/2026-12-17-live-connections-step4b-cpu-max.md))
- [ ] 5+ More live streams (agent status, All Servers, alerts), then browser terminal (WebSocket)

**Step 3b onwards:** [design](docs/superpowers/specs/2026-12-17-step3b-alert-rules.md) (approach A — minimal threshold; owner 2026-12-17)

- [x] **Piece 1:** `alert_rules` table + REST CRUD (`/api/alert-rules`) — [plan](docs/superpowers/plans/2026-12-17-step3b-piece1-alert-rules-crud.md) — done 2026-12-17 (curl create/list/get/patch/delete + bad metric 400)
- [x] **Piece 2:** `alerts` table + evaluator + `GET /api/alerts` — [plan](docs/superpowers/plans/2026-12-17-step3b-piece2-alerts-evaluator.md) — done 2026-12-18 (VM: `cpu.max` > 50 → firing → resolved)
- [x] **Piece 3:** Alerts API (ack/resolve/assign/silence) + Alerts page off mocks — [plan](docs/superpowers/plans/2026-12-18-step3b-piece3-alerts-ui.md) — done 2026-12-18 (browser shows real VM alerts)
- [x] **Piece 3b:** Alert Rules page off mocks — [plan](docs/superpowers/plans/2026-12-18-step3b-alert-rules-ui.md) — done 2026-12-18 (approach A; create from UI; disk evaluator device fix)
- [x] **Piece 4:** Trouble 2 s detail storage (hard cap) — [design](docs/superpowers/specs/2026-12-19-step3b-piece4-trouble-detail.md) · [DIY plan](docs/superpowers/plans/2026-12-19-step3b-piece4-trouble-detail.md) — done 2026-12-19 (approach A; agent 0.5.0; VM: ~2 s `metric_points` while firing, back to ~15 s after off)
- [x] Incidents API – swap `useIncidents`; create an incident from an alert — [design](docs/superpowers/specs/2026-12-19-step3b-incidents-api.md) · [DIY plan](docs/superpowers/plans/2026-12-19-step3b-incidents-api.md) — done 2026-12-19 (approach A; thin table + REST; Alerts → Create incident; mock seed cleared)
- [ ] Every mutation writes an audit event; Audit Logs page reads it
- [ ] Notifications: email/webhook adapter

**Done when:** a real host reporting high CPU fires an alert visible on the Alerts page, can be escalated to an incident, and appears in the audit log.

## Phase 4 – Broaden data sources

Maintenance windows (with alert suppression) · synthetic HTTP/SSL checks + real SLA reports · logs and events ingestion/search · scheduled tasks and backup workers · **network devices via Python adapters** (Netmiko/NAPALM for SSH/CLI, SNMP collector) behind gRPC · cloud and Kubernetes connectors (Go).

## Phase 5 – Advanced

OpenTelemetry traces/APM · dependency graph and root-cause analysis · anomaly detection and baselines · capacity forecasting · custom dashboards · multi-tenant hardening, HA and retention tiers.

---

## Next action

**Next:** Audit log — every mutation writes an audit event; Audit Logs page reads it (Step 3b after Incidents).

Details: [docs/PHASE3.md](docs/PHASE3.md) · [docs/PHASE2.md](docs/PHASE2.md) · [docs/BACKEND.md](docs/BACKEND.md) · [docs/LOCAL_INFRA.md](docs/LOCAL_INFRA.md).
