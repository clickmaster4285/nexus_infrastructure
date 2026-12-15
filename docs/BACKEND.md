# Backend guide

_Last updated: 2026-12-02_

How the Nexus backend is structured, what each tool is for, and when to install things.
Written for people who know MERN (Express + React) and are learning the Go stack.

Roadmap context: [PLAN.md](../PLAN.md). High-level system diagram: [ARCHITECTURE.md](ARCHITECTURE.md).
Local Docker / ports / pgAdmin: [LOCAL_INFRA.md](LOCAL_INFRA.md).

---

## Current status

| Piece | Status |
|---|---|
| `frontend/` | Next.js app; login, sites, resources and agent/metrics pages on the API, the rest on mock data |
| `backend/core` | Go API: auth + sessions, sites, resources, agent enroll/ingest, enrollment tokens, metrics query |
| `backend/agent` | **Separate Go module**: `nexus-agent` host agent (gopsutil, systemd, gRPC stream to core). See [PHASE3.md](PHASE3.md) |
| Docker Compose | `nexus-db` Timescale on host port **5433**; `timescaledb` extension **enabled** (2026-12-02) |
| Migrations | users, sessions, sites (+ soft delete), resources (+ seed), `metric_points` hypertable + 1m/1h aggregates, enrollment_tokens, agents |
| Next | Phase 3a-G (agent on the spare Linux PC), then 3b alert rules — see [PLAN.md](../PLAN.md) |

We install tools and libraries **one step at a time**, only when the current task needs them.
Do **not** delete project files without asking the human first — list what to remove; they delete.

---

## MERN → Nexus backend map

If you know Express, use this table:

| MERN (Express) | Nexus Go | Role |
|---|---|---|
| `backend/server.js` | `backend/core/cmd/server/main.go` | Process entry point (`main`) |
| `backend/package.json` | `backend/core/go.mod` | Module name + dependency list |
| `node_modules/` | module cache (`$GOPATH/pkg/mod`) | Downloaded packages (not committed) |
| `npm install` | `go mod tidy` / `go get` | Resolve and download deps |
| `npm start` / `node server.js` | `go run ./cmd/server` | Run the API |
| `backend/routes/` | `backend/core/internal/api/` | URL → handler wiring |
| `backend/controllers/` | handlers in `internal/api/` | Request logic (often same package as routes) |
| `backend/middleware/` | chi middleware under `internal/api/middleware/` | Auth, logging, CORS, etc. |
| `backend/models/` + ORM | SQL in `internal/db/queries/` + **sqlc** generated Go | Typed DB access (no GORM) |
| Prisma / Knex migrate | **goose** under `backend/core/migrations/` | Schema versioning |
| `.env` | `.env` + `.env.example` | Config (never commit secrets) |
| MongoDB / Atlas | PostgreSQL + **TimescaleDB** (Docker) | App data + time-series metrics |
| `frontend/` React | `frontend/` Next.js | Already exists |

**Mental model**

- `go.mod` ≈ `package.json`
- One compiled binary ≈ running `node server.js`
- Go has **no runtime `require()`** of loose folders the same way Node does: you import packages; the compiler builds one binary.

---

## Target folder structure

Grow this tree as Phase 2 progresses. Empty folders are fine until the feature lands.

```
NexusInfra/
├── frontend/                      # Next.js UI (existing)
├── backend/
│   ├── core/                      # Go API – the “Express app”
│   │   ├── cmd/
│   │   │   └── server/
│   │   │       └── main.go        # entry point ≈ server.js
│   │   ├── internal/              # private app code (not importable by others)
│   │   │   ├── api/               # HTTP routes + handlers ≈ routes/; agent gRPC service (agent_grpc.go)
│   │   │   │   └── middleware/    # auth, logging, … (later)
│   │   │   ├── auth/              # sessions, password hashing (later)
│   │   │   └── db/                # sqlc: queries + generated code (later)
│   │   ├── migrations/            # goose SQL files (later)
│   │   ├── go.mod                 # ≈ package.json
│   │   └── go.sum                 # locked checksums (like package-lock)
│   ├── agent/                     # nexus-agent host agent (own go.mod; Phase 3a)
│   │   ├── cmd/nexus-agent/       # CLI: enroll · run · install-service · version
│   │   └── internal/              # collect · buffer · client · runner · service · config · wire
│   ├── proto/                     # own go.mod: .proto contracts + generated Go in gen/ (agent ↔ core; Python later)
│   │                              # core and agent use it via `replace … => ../proto`
│   └── adapters/                  # Python device services (Phase 4+)
│       └── <name>/                # one small service per adapter
├── docker-compose.yml             # Postgres/Timescale (+ NATS later)
├── .env.example                   # documented env vars
└── docs/
    └── BACKEND.md                 # this file
```

### Why `cmd/` and `internal/`?

| Path | Meaning |
|---|---|
| `cmd/server/` | **Runnable** programs. One folder per binary. `main` package lives here. |
| `internal/` | App libraries that other Go modules **cannot** import. Keeps the public surface small. |
| `migrations/` | Plain SQL (or Go) migration files owned by goose. |

This is idiomatic Go layout, not a random Nest/Express clone — but the **roles** match what you already know.

---

## Decided stack (what each piece is)

From [PLAN.md](../PLAN.md): **chi · sqlc · goose · PostgreSQL/TimescaleDB · NATS (later)**.

### Runtime libraries (added with `go get` inside `backend/core`)

| Library | Install when | What it does |
|---|---|---|
| **chi** (`go-chi/chi`) | First real HTTP routes | Lightweight router on stdlib `net/http`. Like Express `Router`, thinner than Nest. |
| **pgx** | First DB connection | Postgres driver used with sqlc. |
| **godotenv** (optional) | When `.env` loading is needed | Load env files in local dev. |
| **connect** (`connectrpc.com/connect`) + **protobuf** (`google.golang.org/protobuf`) | Agent ↔ API gRPC (Step 3) + browser WatchMetrics (Step 4, 2026-12-15) | One library serves real gRPC to the agent and Connect server-streaming to the browser on the normal `net/http` server. Used by `backend/core` and `backend/agent`. |

We are **not** using Gin, Echo, or GORM for the core (unless the plan changes).

### Host CLI tools (installed once with `go install`)

| Tool | Install when | What it does |
|---|---|---|
| **sqlc** | First typed SQL queries | You write SQL → generates type-safe Go. Opposite of an ORM (SQL stays explicit). |
| **goose** | First schema change | Runs versioned migrations (`up` / `down`). Like Prisma migrate / Knex / Flyway. |
| **buf** | First `.proto` (2026-12-10) | Lints `.proto` files and runs the code generators (`cd backend/proto && buf generate`). Replaces calling `protoc` by hand. |
| **protoc-gen-go** | With buf | Generates the Go message types (`*.pb.go`). |
| **protoc-gen-connect-go** | With buf | Generates the Connect/gRPC client and server stubs (`*connect/*.connect.go`). |

```bash
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/pressly/goose/v3/cmd/goose@latest
go install github.com/bufbuild/buf/cmd/buf@latest
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install connectrpc.com/connect/cmd/protoc-gen-connect-go@latest
```

Generated code in `backend/proto/gen/` is committed, so building core or agent needs none of these three.

Binaries land in `$(go env GOPATH)/bin` (usually `~/go/bin`). Ensure that directory is on your `PATH`.

### Infra via Docker Compose (not installed on the host)

| Service | Image (typical) | When |
|---|---|---|
| **PostgreSQL + TimescaleDB** | `timescale/timescaledb` | When we need a real DB |
| **NATS JetStream** | `nats` with JetStream | When async jobs arrive |

Use `docker compose` (plugin). Do **not** install a local Postgres server unless you have a reason.

### Later (do not install now)

| Tool | Phase |
|---|---|
| Python protobuf / gRPC generators | Python adapters (reuse `backend/proto`) |
| `nats` CLI | Debugging JetStream |
| `air` | Optional Go hot reload |
| Python Netmiko / NAPALM / Scrapli | Network device adapters |

---

## Go vs “Golang”

| | |
|---|---|
| Official name | **Go** |
| Nickname | **Golang** (search-friendly; site is golang.org) |
| Same language? | Yes |

---

## chi vs gin vs echo (why chi)

| | **chi** | **gin** | **echo** |
|---|---|---|---|
| Style | Thin, stdlib-compatible | Batteries-included | Middle ground |
| Nexus | **Chosen** | Not used | Was an alternative |

chi composes well with standard `net/http` middleware and stays close to plain Go.

---

## goose vs gorm vs sqlc

| Tool | Job |
|---|---|
| **goose** | Change schema over time (migrations) |
| **GORM** | ORM – talk to DB via Go structs (we are **not** using this for core) |
| **sqlc** | Write SQL → generate typed Go functions |

Together for Nexus: **goose** migrates schema → you write SQL queries → **sqlc** generates the Go you call from handlers.

---

## TimescaleDB

PostgreSQL extension for **time-series** data (metrics, heartbeats, latency over time).

- Same SQL/joins/tools as Postgres
- Adds hypertables, retention, continuous aggregates
- Nexus plan: **one database** for app tables (users, devices, incidents) **and** metrics
- **In use since Phase 3a:** `metric_points` hypertable (1-day chunks, raw kept 7 d), continuous aggregates `metric_points_1m` (90 d) and `metric_points_1h` (365 d). Enabled by migration `20261203090000_timescale_metrics.sql`; the aggregate migration needs `-- +goose NO TRANSACTION`. Details: [PHASE3.md](PHASE3.md#turning-on-timescaledb)

---

## How a request will flow (target)

```
Browser / Next.js hook
  → GET /api/...
Go (chi router in internal/api)
  → auth middleware (session cookie)
  → handler
  → sqlc-generated query (pgx → Postgres/Timescale)
  → JSON response (same shape the frontend hooks already expect)
```

Frontend hooks are written so the body can later become `fetch("/api/...")` **without changing the return shape**. Preserve that contract.

Python adapters (later) sit **beside** the Go core, talk gRPC, and are small/stateless. Go must tolerate adapter downtime (retry / degrade / alert). See PLAN.md guardrails.

---

## Install-as-you-go checklist

Do **not** install everything up front.

| Step | Need | Action | Done? |
|---|---|---|---|
| 1. Hello HTTP server | Go | Scaffold `backend/core`, listen + JSON | ✅ |
| 2. Real routes | **chi** | `go get` chi, `internal/api` | ✅ |
| 3. Database | Docker Compose + Timescale | `docker compose up -d` (port 5433) | ✅ |
| 4. DB ping | **pgx** + godotenv | `/health` → `{"ok":true,"db":"up"}` | ✅ |
| 5. Schema | **goose** | `users` migration applied | ✅ |
| 6. Queries | **sqlc** | `CreateUser` / `GetUserByEmail` | ✅ |
| 7. Auth HTTP | bcrypt | `POST /auth/register`, `POST /auth/login` | ✅ |
| 8. Sessions | HTTP-only cookie | login sets cookie; `/auth/me` + `/auth/logout` | ✅ |
| 9. Auth middleware | `requireAuth` + `/api/protected` test | ✅ |
| 10. **Step 1** | Axios + React Query + login UI + CORS | ✅ ([PHASE2.md](PHASE2.md)) |
| 11. **Step 2a** | `sites` schema + seed + `/api/sites` CRUD | API ✅ · page ✅ · form ✅ · soft delete ✅ |
| 11b. **Step 2b** | Resources schema + API (`site_id` FK) | schema ✅ · seed ✅ · `GET /api/resources[/:id]` ✅ · `POST/PATCH/DELETE /api/resources` ✅ |
| 12. **Step 3** | All Servers / Network Devices / resource detail from API | ✅ |
| 13. **Phase 3a** | TimescaleDB metrics + agent API + `backend/agent` (**gopsutil v4**, **yaml.v3**) | A–G ✅ · live connections 1–4 ✅ (agent 0.3.0 + browser WatchMetrics; VM Done-when 2026-12-15) — [PHASE3.md](PHASE3.md) |

---

## Goose workflow (create vs up)

Goose = versioned schema changes (like Prisma migrate / Knex).

### Create a migration file (does **not** touch the DB)

```bash
cd backend/core
mkdir -p migrations
goose -dir migrations create create_users sql
```

| Part | Purpose |
|---|---|
| `mkdir -p migrations` | Folder for migration SQL files |
| `goose … create create_users sql` | New empty file e.g. `YYYYMMDDHHMMSS_create_users.sql` |

You then edit that file:

- `-- +goose Up` — SQL to apply (`CREATE TABLE …`)
- `-- +goose Down` — SQL to undo (`DROP TABLE …`)

### Apply migrations (changes the real DB)

```bash
export DATABASE_URL='postgres://nexus:nexus@localhost:5433/nexus?sslmode=disable'
goose -dir migrations postgres "$DATABASE_URL" up
```

| Part | Purpose |
|---|---|
| `DATABASE_URL` | How to reach Nexus DB |
| `goose … up` | Run any migration files not yet recorded |

Goose records progress in table **`goose_db_version`** (in schema `public`).

```
create  →  write the recipe (file in repo)
up      →  cook it (alter the database)
down    →  undo the latest migration
```

**Source of truth for schema = migration files in git**, not only what you click in pgAdmin.

Inspect after `up`:

- pgAdmin: `nexus` → Schemas → **`public`** → Tables (`users`, `goose_db_version`)
- or: `psql "$DATABASE_URL" -c '\dt'`

---

## sqlc workflow (queries)

| Piece | Role |
|---|---|
| `migrations/*.sql` | Schema (goose) — sqlc reads this as schema |
| `internal/db/queries/*.sql` | Hand-written queries you own |
| `sqlc.yaml` | Config (`sqlc generate`) |
| `internal/db/sqlc/*.go` | **Generated** — do not edit by hand |

```bash
# after adding/editing internal/db/queries/*.sql
cd backend/core
sqlc generate
```

### How to call generated queries (example: users)

After `sqlc generate`, handlers use the pool like this:

```go
q := sqlc.New(pool)

// Register path: store a HASH, never the plain password
user, err := q.CreateUser(ctx, sqlc.CreateUserParams{
    Email:        "a@b.com",
    PasswordHash: hashed, // bcrypt output, never plain text
    Name:         "Ada",
})

// Login path: load user, then compare plain password to PasswordHash with bcrypt
user, err := q.GetUserByEmail(ctx, "a@b.com")
```

| Piece | Meaning |
|---|---|
| `pool` | pgx connection pool from `db.Connect` |
| `sqlc.New(pool)` | Querier that runs the generated SQL |
| `CreateUserParams` | Typed args for `$1, $2, $3` |
| `hashed` | Result of `bcrypt.GenerateFromPassword(...)` |

**Password rule**

- DB column `password_hash` and sqlc’s `User.PasswordHash` are for **server-side** use (login compare).
- Fine that `GetUserByEmail` returns `password_hash` to Go code.
- **Never** put `password_hash` in JSON sent to the browser. In handlers, respond with a safe shape only, e.g. `{ "id", "email", "name" }` — strip the hash.

```go
// safe response example
type publicUser struct {
    ID    string `json:"id"`
    Email string `json:"email"`
    Name  string `json:"name"`
}
```

Plain password exists only in the HTTP request body for a moment; hash it, then discard. Store only the hash.

---

## Auth + sessions (current)

| Endpoint | Behavior |
|---|---|
| `POST /auth/register` | bcrypt hash → `users` row → create session + `nexus_session` cookie → public user JSON |
| `POST /auth/login` | verify bcrypt → create session + cookie → public user JSON |
| `GET /auth/me` | read cookie → hash token → `sessions` → `users` → public user (or 401) |
| `POST /auth/logout` | delete session by token hash → clear cookie → 204 |

Cookie: **HttpOnly**, name `nexus_session`. DB stores **SHA-256 hash** of the token, not the raw value.

Manual test (cookie jar):

```bash
curl -s -c /tmp/nexus-cookies -X POST http://localhost:5000/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"ada@nexus.local","password":"secret123"}'

curl -s -b /tmp/nexus-cookies http://localhost:5000/auth/me
curl -s -b /tmp/nexus-cookies -c /tmp/nexus-cookies -X POST http://localhost:5000/auth/logout -w "%{http_code}\n"
curl -s -b /tmp/nexus-cookies http://localhost:5000/auth/me   # unauthorized
```

---

## Prerequisites already expected on the machine

| Tool | Notes |
|---|---|
| Go (≥ 1.22 recommended; project machines may be newer) | `go version` |
| Docker + `docker compose` | For Postgres/Timescale |
| `psql` client (optional) | Handy for inspecting the DB |
| Node 20+ / npm | Frontend only |
| Python 3 | Adapters later |

### If `go install` fails with `sum.golang.org` / DNS timeout

That is a **network/DNS** problem (often `127.0.0.53` not resolving), not a bad package name.

```bash
# Diagnose
getent hosts proxy.golang.org
getent hosts sum.golang.org

# After DNS works:
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/pressly/goose/v3/cmd/goose@latest
```

Temporary workaround only if the module proxy works but the checksum DB does not:

```bash
GOSUMDB=off go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
```

Prefer fixing DNS over leaving `GOSUMDB=off` permanently.

---

## Common commands (once scaffolded)

Run from `backend/core/` unless noted.

| Command | Purpose |
|---|---|
| `go run ./cmd/server` | Start API (dev) |
| `go build -o bin/server ./cmd/server` | Build binary |
| `go mod tidy` | Sync `go.mod` / `go.sum` with imports |
| `go get github.com/go-chi/chi/v5` | Add chi when routes start |
| `sqlc generate` | Regenerate typed query code |
| `goose -dir migrations create name sql` | New empty migration file |
| `goose -dir migrations postgres "$DATABASE_URL" up` | Apply pending migrations |
| `goose -dir migrations postgres "$DATABASE_URL" down` | Roll back one migration |
| `docker compose up -d` | Start DB from repo root (service name: `db`) |

---

## Related docs

| Doc | Contents |
|---|---|
| [PLAN.md](../PLAN.md) | Phases, decided stack, next actions |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Frontend wiring + target backend diagram |
| [LOCAL_INFRA.md](LOCAL_INFRA.md) | Ports 5432/5433, Docker, pgAdmin, local pattern |
| [STATUS.md](STATUS.md) | What exists / what is broken |
| [CONVENTIONS.md](CONVENTIONS.md) | Frontend coding rules |
| [CLAUDE.md](../CLAUDE.md) | Quick repo orientation for agents/humans |
