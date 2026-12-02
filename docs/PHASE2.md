# Phase 2 plan — close auth first, then resources

_Last updated: 2026-11-30_

Agreed approach: **finish one vertical check before the next big backend slice.**

1. **Step 1 — Auth end-to-end** (backend + existing login UI) ← do this now  
2. **Step 2 — Resources / servers API** (All Servers data)  
3. **Step 3 — Wire servers UI** to that API  

Roadmap parent: [PLAN.md](../PLAN.md). Local Docker: [LOCAL_INFRA.md](LOCAL_INFRA.md). Go layout/tools: [BACKEND.md](BACKEND.md).

---

## Why Step 1 before resources

Backend auth is already working via curl:

| Endpoint | Status |
|---|---|
| `POST /auth/register` | ✅ bcrypt + session cookie |
| `POST /auth/login` | ✅ |
| `GET /auth/me` | ✅ |
| `POST /auth/logout` | ✅ |
| `requireAuth` + `GET /api/protected` | ✅ 401 without cookie |

Frontend login page **exists** (`frontend/src/app/login/page.tsx`) but still does:

```ts
// Any credentials are accepted in this demo — straight to the overview.
router.push("/overview/executive");
```

So we have a **mock UI** and a **real API** that are not connected.  
Closing that gap is the “Step 1 check”: prove a human can use the real login screen against the real Go API, then move on with confidence.

Resources/servers without a real login loop leaves auth half-finished.

---

## Step 1 — Auth close-the-loop (current focus)

### Goal

> From the browser: open `/login` → sign in with `ada@nexus.local` / `secret123` → land on the dashboard **only if** the Go API accepts the password and sets `nexus_session`. Logout clears the session. Visiting a protected API without a cookie fails.

Dashboard pages can **still use mock server data** for now. Step 1 is **identity only**, not All Servers from DB.

### Backend (already done)

- users + sessions tables (goose)  
- sqlc user/session queries  
- chi routes + HttpOnly cookie  
- `requireAuth` middleware  

Optional polish still OK during Step 1:

- CORS so browser on `:3000` can call API on `:5000` with cookies  
- `restart: unless-stopped` on `nexus-db` (reboot convenience)  

### Frontend work (to do)

| Item | Purpose |
|---|---|
| **Axios** + **TanStack Query** (decided) | See [CONVENTIONS.md](CONVENTIONS.md) — do not use plain fetch/Redux for API |
| `lib/api.ts`, `lib/auth-api.ts`, `hooks/useAuth.ts` | Shared client + `useLogin` / `useMe` / `useLogout` |
| Login page | Wired to `useLogin()` (real `/auth/login`) |
| Logout in shell | ✅ header profile → `useLogout()` → `/login` |
| `proxy.ts` (Next 16) | ✅ cookie + `/auth/me`; redirect to `/login` if invalid |
| API reachability | **Approach 1 (current):** Axios → `NEXT_PUBLIC_API_URL` (e.g. `http://192.168.88.xx:5000`) + Go `CORS_ORIGINS`. |

### Cookie / CORS note (important)

Browser rules:

- Cookie is set by Go on `:5000`  
- Page runs on `:3000`  

For cross-origin cookies you need:

- Go: `Access-Control-Allow-Origin: http://localhost:3000` (not `*`), `Allow-Credentials: true`  
- Cookie: often `SameSite=Lax` is OK for top-level navigations; for XHR/fetch cross-site may need careful setup  
- Frontend: `credentials: "include"`  

**Chosen local pattern:** browser calls Go directly at `NEXT_PUBLIC_API_URL` (default `http://localhost:5000`) with Axios `withCredentials: true`. Go `withCORS` reflects allowed origins (`CORS_ORIGINS`, default `http://localhost:3000`) and `Access-Control-Allow-Credentials: true`.

### Step 1 acceptance checklist

- [ ] `docker compose up -d` → DB up  
- [ ] `go run ./cmd/server` → API on `:5000`  
- [ ] `npm run dev` → UI on `:3000`  
- [ ] Login page with **wrong** password → error, stay on `/login`  
- [ ] Login with **ada@nexus.local / secret123** → redirect to overview  
- [ ] `GET /auth/me` (via helper) returns Ada after login  
- [ ] Logout → cookie cleared; `/auth/me` unauthorized  
- [ ] (Optional) `proxy.ts` blocks dashboard without session  

When that list is green → **Step 1 complete**. Then resources.

---

## Step 2 — Sites first, then resources linked to sites

**UI entry:** `/infrastructure/server-sites` (today: mock `server-sites-dashboard.tsx`).

### Product model

```text
Site (DC / office / edge location)
  └── resources (servers, network devices, IoT, …)
        each row has site_id → sites.id
```

Configure and manage **sites** first. Then attach servers / devices / IoT to a site.

### Step 2a — Sites API + manage UI

| # | Work | Status |
|---|---|---|
| A | goose `sites` table (name, code, city, country, lat/lng, status, …) | ✅ `20261201090000_create_sites.sql` |
| B | sqlc list/get/create/update (delete later if needed) | ✅ `internal/db/queries/sites.sql` |
| C | Protected routes: `GET/POST /api/sites`, `GET/PATCH /api/sites/:id` | ✅ `internal/api/sites.go` |
| D | Seed a few sites (match current mock DC-1… names if useful) | ✅ `20261201090100_seed_sites.sql` (DC-1…DC-5) |
| E | Wire `/infrastructure/server-sites` off mocks → Axios + React Query | ✅ `lib/sites-api.ts` · `hooks/useSites.ts` · `utils/siteStats.ts` |
| F | Add / edit site form | ✅ `components/infrastructure/site-form-dialog.tsx` |
| G | Soft delete: `deleted_at` column + `DELETE /api/sites/:id` | ✅ `20261202090000_sites_soft_delete.sql` · Delete in Edit dialog |

**Decisions (2a backend):**
- `code` is unique and stored upper-case (`dc-1` → `DC-1`); `countryCode` is ISO alpha-2, upper-case.
- `status` ∈ `healthy | degraded | offline | maintenance` (DB `CHECK` + handler validation). Manual for now; computed from resources/metrics later.
- `lat`/`lng` are required (every site goes on the map) and range-checked in DB and handler.
- JSON is **camelCase** (`countryCode`, `createdAt`) so it maps straight onto TS types; DB columns stay snake_case.
- `PATCH` is partial: omitted fields keep their value (Go pointer fields → SQL `NULL` → `COALESCE`).
- Errors: 400 validation / bad id · 401 no session · 404 unknown id · 409 duplicate `code`.
- Seed lives in a goose migration (dev convenience, reversible with `goose down`). **Agreed:** move it to a separate seed command before any real deployment.
- **Delete = soft delete (decided 2026-12-01).** Add `deleted_at TIMESTAMPTZ NULL`; list/get filter `deleted_at IS NULL`; `DELETE` sets it. Swap `UNIQUE(code)` for a partial unique index `WHERE deleted_at IS NULL` so a code can be reused after delete.
- The human runs goose migrations themselves; Claude writes the files and hands over the command.

**Decisions (2a frontend):**
- Server Sites page reads only `GET /api/sites`. All site mock data was removed from the page (no fake uptime, performance chart, capacity, MTTR or events). Those panels return when metrics/events have a real source (Phase 3).
- API client `lib/sites-api.ts` (Axios) → `hooks/useSites.ts` (React Query, keys `["sites", …]`) → pure helpers `utils/siteStats.ts`.
- Add/Edit share one dialog. Client validation mirrors the Go handler; a 409 shows on the Code field. Edit PATCHes only changed fields.
- Delete lives in the Edit dialog footer with an inline confirm (no separate confirm-dialog primitive). `DELETE` returns 204; 404 if missing or already deleted.
- The Leaflet map wrapper uses `isolate` so Leaflet's z-index 400+ panes can't paint over dialogs.
- Map adapter `siteToMapSite` maps `healthy→online`, `degraded|maintenance→warning`, `offline→critical`. Map popup health shows 0% until metrics exist.

### Step 2b — Resources (servers / devices / IoT) linked to sites

| # | Work |
|---|---|
| A | goose `resources` with `site_id` FK + `kind` (`server` \| `network` \| `iot` \| …), `source`, `external_id`, `attributes` — see decisions below |
| B | sqlc list/get (filter by `site_id`, `kind`); site delete → 409 if it has live resources |
| C | `GET /api/resources?site_id=&kind=` + `GET /api/resources/:id` |
| D | Seed servers under sites |
| E | All Servers / device pages read API; site detail shows its resources — ✅ Site Detail (`/infrastructure/server-sites/[siteId]`) · All Servers · Network Devices · Resource Detail (`/infrastructure/resources/[id]`) · Add Resource form (`POST /api/resources`) |

**Decisions (2b, 2026-12-02):**
- **One `resources` table for every kind** (`server | network | iot | storage | other`). Alerts, incidents, backups, maintenance, tags, map and search all point at "a resource". Servers / Network Devices / IoT pages are filtered views (`?kind=`), not separate tables.
- **Common columns + `attributes JSONB`** for kind-specific fields (server: `os`, `provider`, `role`; network: `deviceType`, …). Promote a key to a real column only when we need to filter/index on it.
- **How resources get in** (`source` column): `manual` (form, now) · `agent` (host agent, Phase 3: the server's own hardware/OS/metrics) · `discovery` (site collector: same agent in collector mode on one server per site, scans the site via ping/SNMP/LLDP; Python adapters) · `cloud` (provider API).
- **Discovered items start as `status = pending`** and a person approves them, so laptops/phones found by a scan never enter the inventory.
- **`external_id`** = stable identity independent of how a thing was found, used to de-duplicate (agent + scan finding the same box). Prefixed: `serial:…`, `mac:…`, `aws:i-…`. Unique among live rows; NULL for manual entries without one.
- **`last_seen_at`**: last report from an agent/collector; NULL for manual-only resources.
- **CPU / memory / disk / latency / uptime are not columns**: they are metrics (Phase 3, Timescale). Pages show "—" until then.
- **Soft delete** like sites (`deleted_at`). **A site with live resources cannot be deleted** → `DELETE /api/sites/:id` returns 409.
- **Agents push outward only** (HTTPS, per-agent token); we never connect into a customer network.
- **Frontend (2b-E):** `lib/resources-api.ts` → `hooks/useResources.ts` (keys `["resources", …]`) → `utils/resourceStats.ts`; one shared `components/resources/resources-table.tsx` for Site Detail and All Servers. Every resource name links to the **Resource Detail** page `/infrastructure/resources/[id]` (all kinds). The old mock Server Details route `/infrastructure/server-details/[name]` stays only because ~7 mock pages (certificates, backups, maintenance, runbooks, auth events, topology, vulnerabilities) link to it by mock name; retire it when those pages move to the API. `mocks/servers.ts` stays for the same reason.
- **Manual add (`POST /api/resources`):** `source` is always `manual` (server-side); `pending` can't be chosen by hand; the site must be live (checked inside the INSERT). Bad IP → 400, duplicate `externalId` → 409.
- **Edit / delete (`PATCH` / `DELETE /api/resources/:id`):** PATCH is partial (omitted = keep); for `ip`, `publicIp`, `externalId` an empty string clears it; `attributes` replaces the whole object (the form keeps keys it doesn't manage). Moving to another site is allowed if that site is live. Nothing can be set back to `pending`; setting a pending resource to any other status **approves** it (Approve button on the detail page). DELETE is a soft delete (204 / 404). Edit + Delete live in the resource detail page's Edit dialog, like sites.

### Out of scope for Step 2

- Live metrics / Timescale hypertables (Phase 3)  
- Full mock field parity on day one  
- Organizations / RBAC  

---

## Step 3 — Broader UI swap

After 2a/2b: All Servers, Server Details, and site detail panels use the API; other domains can stay on mocks.

---

## Full Phase 2 map (PLAN checklist, ordered)

```text
✅ Scaffold backend/core + Compose Timescale (:5433) + .env
✅ chi, /health, pgx
✅ goose users + sessions
✅ sqlc users/sessions
✅ Auth HTTP + cookies + requireAuth
✅ Step 1: login UI + logout + proxy.ts (approach 1 CORS)
✅ Step 2a: sites schema + API ✅ · server-sites UI (read) ✅ · add/edit form ✅ · soft delete ✅
⬜ Step 2b: resources (servers/devices/IoT) with site_id
⬜ Step 3: broader inventory UI from API
⬜ (Later) roles, orgs, audit_events, OpenAPI, proto, NATS, full seed
```

OpenAPI / proto / NATS stay **later** — not required for Step 1–3.

---

## Day-to-day commands (reminder)

```bash
# DB
cd ~/projects/NexusInfra && docker compose up -d

# API
cd ~/projects/NexusInfra/backend/core && go run ./cmd/server

# UI
cd ~/projects/NexusInfra/frontend && npm run dev
```

Demo user (from earlier curl register):

```text
email:    ada@nexus.local
password: secret123
```

---

## Related docs

| Doc | Use |
|---|---|
| [BACKEND.md](BACKEND.md) | Go structure, goose/sqlc, auth API reference |
| [LOCAL_INFRA.md](LOCAL_INFRA.md) | Ports, pgAdmin, reboot → `compose up` |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Frontend data flow |
| [PLAN.md](../PLAN.md) | Phases 2–5 |
