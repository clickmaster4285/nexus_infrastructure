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

## Step 2 — Resources / servers API (after Step 1)

### Goal

> Authenticated `GET /api/resources` and `GET /api/resources/:id` return server inventory from Postgres (behind `requireAuth`).

### Why

Phase 2 “done when” in PLAN: All Servers + Server Details load from the API.  
That needs a `resources` table and protected routes — **after** login works in the browser.

### Substeps

| # | Work |
|---|---|
| A | goose `create_resources` — inventory columns (name, host, ip, os, env, …) |
| B | sqlc `ListResources` / `GetResourceByID` (+ optional create for seed) |
| C | Handlers under `requireAuth` group |
| D | Seed rows (mock-like servers) |
| E | curl with cookie jar proves list/detail + 401 without cookie |

### Out of scope for Step 2

- Live CPU/memory time series (Phase 3 / Timescale)  
- Full parity with every mock `Server` field on day one  
- Organizations / RBAC  

UI still on mocks until Step 3.

---

## Step 3 — Wire All Servers UI (after Step 2)

| Work | Purpose |
|---|---|
| Typed client / types | Replace or mirror mock `Server` shape from API |
| Swap All Servers hook | `fetch("/api/resources")` + credentials |
| Swap Server Details | `fetch("/api/resources/:id")` |
| Keep other pages on mocks | Don’t boil the ocean |

Then Phase 2 “done when” is truly met.

---

## Full Phase 2 map (PLAN checklist, ordered)

```text
✅ Scaffold backend/core + Compose Timescale (:5433) + .env
✅ chi, /health, pgx
✅ goose users + sessions
✅ sqlc users/sessions
✅ Auth HTTP + cookies + requireAuth
⬜ Step 1: Connect login UI + proxy/CORS + logout in UI
⬜ Step 2: resources schema + API + seed
⬜ Step 3: All Servers / Details from API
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
