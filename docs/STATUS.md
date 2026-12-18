# Project Status

_Snapshot: 2026-12-02 (Phase 3a built), branch `mod/sites`. Earlier snapshot: 2026-11-27 (after Phase 1)._

## Summary

- **Frontend:** large, polished UI prototype. 63 routes (47 prerendered pages), ~320 source files, ~12k lines of mock data. Typecheck passes.
- **Backend:** Go API in `backend/core` (auth + sessions, sites, resources, agent enroll/ingest, enrollment tokens, metrics query, **alert rules CRUD**, **alert evaluator**, alerts list/ack/assign/silence/resolve) on Postgres + TimescaleDB; host agent `nexus-agent` in `backend/agent`. **Alerts** and **Alert Rules** pages read the API (rules UI maps minimal threshold API → rich mock shape; mute → disable). Seed lists removed for API-backed domains (`SAMPLE_ALERTS`, `ALERT_RULE_LIST`, `servers`, `networkDevices`, `nocMapSites` → empty; types/helpers kept). No incidents, audit or notifications yet ([PLAN.md](../PLAN.md)).
- **Data:** login, Server Sites, Site Detail, All Servers, Network Devices and resource detail (with live metrics) come from the API. Every other page is still mock data in browser memory.
- **Quality gates:** `npm run typecheck` (TypeScript 7) only. Lint, tests and CI intentionally not used for now.

## Recent history

| Commit | Change |
|---|---|
| `f4e9366` "hamza code" | Initial import of the Next.js app at the repo root |
| `65e8042` | Moved the app into `frontend/` and created an empty `backend/` |

## Module inventory

Status key: **UI** = page built on mock data · **UI+** = interactive workflows (create/edit/actions) on an in-memory store.

| Section | Pages | Status |
|---|---|---|
| Overview | Executive, Infrastructure Dashboard, Live Operations/NOC, Global Health | UI |
| Infrastructure | Server Sites, All Servers, Server Details/[id], Server Groups, Network Devices, Network Topology, Containers & Docker, Cloud Accounts, Dependencies | UI |
| Monitoring | Metrics Explorer, CPU & Memory, Disk & Storage, Network, Processes & Services, Website & API, Database, Logs Explorer, Events Explorer/[id], Uptime & SLA, Capacity Planning/[id], Monitoring Templates/[id] | UI |
| Operations | Alerts, Alert Rules, Alert Correlation, Incidents (list/new/[id]), Maintenance Windows (list/new/[id]/edit), Scheduled Tasks, Backups & Recovery (+ jobs/[id]), Runbooks (list/[id] editor + runner) | UI+ |
| Members | Members, Member/[id] | UI |
| Security | Overview, Auth Events/[id], Audit Logs/[id], Config Changes/[id], Vulnerability & Patch (CVE/[id], servers/[id]), Certificates/[id], Access Control (users/[id], roles/[id]) | UI |
| Auth | `/login` | UI only – no session; sign-in just navigates to the dashboard |

## Known issues and tech debt

| # | Issue | Where |
|---|---|---|
| 1 | ~~**Duplicate route:** legacy `data-centers-and-locations` still exists next to its replacement `server-sites` (nav points to server-sites)~~ ✅ fixed 2026-11-27 | `app/(dashboard)/infrastructure/data-centers-and-locations/`, `components/infrastructure/data-centers-dashboard.tsx` |
| 2 | ~~**Two StatCards:** `components/shared/stat-card.tsx` is just a re-export of `components/ui/StatCard.tsx`~~ ✅ fixed 2026-11-27 | components/ui, components/shared |
| 3 | **Two chart libraries:** Recharts (~30 files) and ECharts (~43 files); chart wrappers are re-implemented per page | across components |
| 4 | **314 inline `style={{…}}`** usages (mostly bar widths) | across components |
| 5 | ~~**Inconsistent placement:** some dashboards live in `app/` next to `page.tsx` (incidents, runbooks), two live at `components/` root (`audit-logs-dashboard.tsx`, `security-overview-dashboard.tsx`)~~ ✅ fixed 2026-11-27 | see paths |
| 6 | ~~**Mixed file casing:** `StatCard.tsx`, `JobDetail.tsx`, `TasksKpiRow.tsx` vs kebab-case elsewhere~~ ✅ fixed 2026-11-27 | components |
| 7 | ~~**Hooks split across two folders:** `src/hooks/` and `src/mocks/use*.ts`~~ ✅ fixed 2026-11-27 | hooks, mocks |
| 8 | Very large files (several dashboards 800–1000+ lines; `components/monitoring` ≈ 10.6k lines in 20 files) | components/monitoring, backups, maintenance-windows |
| 9 | No auth / route protection; Access Control pages are display-only | — |
| 10 | ~~No tests, no lint, no CI~~ ✅ fixed 2026-11-27 | — |
| 11 | ~~Repo root has no `.gitignore`~~ ✅ fixed 2026-11-27 | / |
| 12 | ~~`next.config.js` hard-codes a LAN dev origin (`192.168.88.36`)~~ ✅ fixed 2026-11-27 | frontend/next.config.js |
| 13 | ~~**Hydration mismatch (React #418)** on ~10 pages (Alerts, Alert Rules, Alert Correlation, Logs, Events, Scheduled Tasks, Backup Job detail, Audit Logs, Live Ops). Seed data is built from `Date.now()` at module load, so build-time HTML ≠ browser render. Existed before the upgrade (confirmed on Next 15 build).~~ ✅ fixed 2026-11-27 | `src/mocks/*.ts` |
| 14 | Recharts 3 / Processes & Services page logs many "ResizeObserver loop" warnings (harmless, noisy) | components/monitoring/processes-services-dashboard.tsx |

## Fixed since the 2026-11-13 audit

- Typecheck errors in the Backup models are resolved – `tsc --noEmit` is clean.

## Dependency upgrade – 2026-11-27

| Package | Before | After |
|---|---|---|
| next | 15.5 | **16.4.6** |
| react / react-dom | 19.0 | 19.3.1 |
| typescript | 5.9 | **7.0.2** (build type-check 34 s → 3 s) |
| recharts | 2.15 | **3.11** |
| lucide-react | 0.468 | **1.82** |
| tailwind-merge | 2.6 | **3.7** |
| @types/* , postcss | — | latest patch |
| simple-icons, @fortawesome/free-brands-svg-icons | installed | **removed** (5 logos moved to react-icons) |

Added `"engines": { "node": ">=20.9.0" }`. Code changes needed: 2 (Recharts Pie hover shape, Tooltip formatter type).
Verified: typecheck ✓, production build ✓ (47 static pages), all 64 routes return 200, every Recharts/ECharts chart renders in a browser.
Left on purpose: `@types/node` stays on 22 to match the installed Node 22.
