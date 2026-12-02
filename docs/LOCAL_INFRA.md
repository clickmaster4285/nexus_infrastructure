# Local infrastructure guide

_Last updated: 2026-11-30_

How local Docker, ports, Postgres/Timescale, and pgAdmin work for Nexus.
For Go folder layout and tools (chi, sqlc, goose): [BACKEND.md](BACKEND.md).
For roadmap: [PLAN.md](../PLAN.md).

**DB progress:** `users` + `sessions` in `public` (goose). Auth + cookies work. After a PC reboot, run `docker compose up -d` — containers stop until Docker starts them again (optional: `restart: unless-stopped` on `db`).

**Auth progress:** register/login/me/logout + `requireAuth` middleware (`GET /api/protected` → 401 without cookie).

---

## What we are building (big picture)

Nexus is turning from a frontend mock prototype into a real stack:

```
Browser / curl / Next.js
    → Go API  (backend/core, host port :5000)
    → PostgreSQL + TimescaleDB  (Docker container nexus-db)
```

| Piece | Role |
|---|---|
| `frontend/` | Next.js UI (today still mostly mock data) |
| `backend/core` | Go API (like Express) |
| chi | HTTP router |
| Docker `nexus-db` | Database (Postgres + Timescale) |
| goose | Schema migrations (create/change tables) |
| sqlc | Hand-written SQL → typed Go |
| `/health` | “Is API + DB up?” |

**Phase 2 goal (useful product slice):** login → All Servers / Server Details load from the API.  
Practice “organizations” CRUD was removed; foundation (API + DB + goose/sqlc) stays.

---

## Typical local pattern (appropriate way)

**Dev (what we do — normal industry pattern):**

```
Repo
├── frontend/           npm run dev     → :3000
├── backend/core/       go run ./cmd/server → :5000
├── docker-compose.yml  DB only (and later NATS, etc.)
└── .env / .env.example
```

| Rule | Why |
|---|---|
| App on the **host**, DB in **Docker** | Easy to debug Go; DB version is shared and repeatable |
| One Compose file **per project** | Nexus does not share multeagent’s Postgres |
| Secrets in `.env`, template in `.env.example` | Don’t commit real secrets |
| Schema via **goose**, not only clicking in pgAdmin | Reproducible; teammates get the same tables |
| Host port may not be 5432 | If another project already bound 5432, map another port |

Putting the Go API itself in Docker is optional and usually comes later.

**Production (later):** API containers talk to a managed Postgres (RDS / Cloud SQL / etc.) on a private network. Laptop port maps like `5433:5432` are mostly a **local** convenience.

---

## Ports — why 5432 and 5433

A **port** is a door on a machine. Only one process can listen on each door on that machine.

- Postgres **inside** a container almost always uses door **5432** (default).
- Your **PC** also has doors. Compose maps PC door → container door.

Nexus `docker-compose.yml`:

```yaml
ports:
  - "5433:5432"
#    ↑     ↑
#    on PC   inside nexus-db container
```

Meaning:

```
You / Go / tools  →  PC :5433  →  forwarded into  →  container :5432 (Postgres)
```

### Why not 5432 for Nexus?

On this machine another stack already uses PC port **5432**:

```
PC :5432  →  multeagent Postgres (multeagent-db-1)
PC :5433  →  Nexus Timescale     (nexus-db)
```

If Nexus also tried `5432:5432`, Docker errors: **port is already allocated**.

**Analogy:** two apartments can both have “internal flat number 5432”. On the street they need different street numbers (5432 vs 5433) so mail goes to the right building.

Inside each container, both DBs still listen on 5432 — that does **not** conflict, because containers have isolated networks.

| Who connects | Use this |
|---|---|
| Go on the host, `psql` on the host | `localhost:5433` |
| Connection string | `postgres://nexus:nexus@localhost:5433/nexus?sslmode=disable` |

---

## This machine — infra sketch

```
┌─ Your PC ──────────────────────────────────────────────┐
│  Go Nexus API                 :5000                    │
│  Next.js (when running)       :3000                    │
│                                                        │
│  Docker                                                    │
│   ├─ nexus-db                 PC:5433 → ctn:5432         │
│   ├─ multeagent-db            PC:5432 → ctn:5432         │
│   ├─ multeagent-pgadmin-1     PC:5050  (pgAdmin UI)      │
│   └─ portainer                PC:9443  (manage containers)│
└────────────────────────────────────────────────────────┘
```

| URL | Tool | Use for |
|---|---|---|
| http://127.0.0.1:5050/browser/ | **pgAdmin** (Docker) | Browse DBs, tables, run SQL |
| https://localhost:9443/ | **Portainer** | Start/stop containers, logs — **not** a SQL table browser |
| terminal `psql` | CLI | Fastest check of tables/data |

Container names like `multeagent-pgadmin-1` come from **that other project’s** Compose (`{project}-{service}-{n}`). Nexus Compose only owns `nexus-db`. Renaming pgAdmin means editing the multeagent stack, not NexusInfra.

---

## pgAdmin: Docker vs native

On this machine pgAdmin is a **Docker container** (`dpage/pgadmin4`, name like `multeagent-pgadmin-1`), **not** a native desktop app.

You open http://127.0.0.1:5050 in your browser, but the pgAdmin **process** runs inside Docker.

### Why `Host = localhost` fails for Nexus

Inside the pgAdmin container, `localhost` / `127.0.0.1` means **the pgAdmin container itself**, not your PC and not `nexus-db`.

Symptom:

```
connection to server at "127.0.0.1", port 5433 failed: Connection refused
```

### How to register the Nexus server in pgAdmin

**Register → Server → Connection**

| Field | Value |
|---|---|
| Name (General) | `Nexus` (label only) |
| Host | Docker **host** IP — not `localhost`. Try `hostname -I \| awk '{print $1}'` or often `172.17.0.1` on Linux |
| Port | `5433` |
| Maintenance database | `nexus` |
| Username | `nexus` |
| Password | `nexus` |

Do **not** use port `5432` for Nexus — that is multeagent’s DB.

### Where tables live in the tree

After connect you should see something like:

```
Servers
├── MulteAgent Brain     ← other project
└── Nexus
    └── Databases
        ├── nexus        ← our app database (use this)
        └── postgres     ← default system DB (ignore for app work)
```

Under **nexus → Schemas**:

| Schema | What it is |
|---|---|
| **`public`** | **Your app tables** (`users`, later `resources`, …). Open this. |
| `_timescaledb_*` | Internal TimescaleDB machinery — do not edit by hand |
| `timescaledb_information` / `timescaledb_experimental` | Timescale views/helpers |

Path to data:

```
Nexus → Databases → nexus → Schemas → public → Tables
```

Right-click a table → **View/Edit Data**, or use **Query Tool**:

```sql
SELECT tablename FROM pg_tables WHERE schemaname = 'public';
SELECT * FROM users;
```

Seeing many `_timescaledb_*` schemas is **normal** — the image is `timescale/timescaledb`, so Timescale extensions are installed even before we create hypertables.

Since Phase 3a (2026-12-02) the `timescaledb` extension is **enabled** in the Nexus database (goose migration). Check: `SELECT extversion FROM pg_extension WHERE extname='timescaledb';` → `2.32.1`. Background jobs (roll-ups, retention): `SELECT hypertable_name, proc_name, config FROM timescaledb_information.jobs;`

---

## Portainer vs pgAdmin

| | Portainer | pgAdmin |
|---|---|---|
| Job | Containers, stacks, logs | SQL, schemas, rows |
| Nexus DB | Find container `nexus-db` | Server “Nexus” → DB `nexus` |
| Optional | Console into `nexus-db` → `psql -U nexus -d nexus` | Query Tool |

---

## Common commands

```bash
# DB up (service name is "db", not "nexusinfra")
cd ~/projects/NexusInfra
docker compose up -d
docker compose up -d db          # same, explicit
docker compose ps

# Connection (host)
export DATABASE_URL='postgres://nexus:nexus@localhost:5433/nexus?sslmode=disable'
psql "$DATABASE_URL" -c '\dt'
psql "$DATABASE_URL" -c '\d users'

# API (always from the Go module root)
cd ~/projects/NexusInfra/backend/core
go run ./cmd/server
curl -s http://localhost:5000/health
# → {"ok":true,"db":"up"}

# Migrations
goose -dir migrations postgres "$DATABASE_URL" up
goose -dir migrations postgres "$DATABASE_URL" down
```

### Compose service vs container name

| | Value |
|---|---|
| Service name (in YAML) | `db` → `docker compose up -d db` |
| Container name | `nexus-db` → what `docker ps` shows |

`docker compose up -d nexusinfra` fails — there is no service called `nexusinfra`.

---

## Env files

| File | Purpose |
|---|---|
| `.env.example` | Documented defaults (safe to commit) |
| `.env` | Local values (gitignored) |

Typical:

```env
PORT=:5000
DATABASE_URL=postgres://nexus:nexus@localhost:5433/nexus?sslmode=disable
```

Shape:

```text
postgres://{user}:{password}@{host}:{port}/{database}?sslmode=disable
```

---

## Mental checklist (appropriate local infra)

1. One Compose per project — Nexus DB is `nexus-db` only.  
2. Don’t fight over host port 5432 — use 5433 (or any free port) when busy.  
3. App on host, DB in Docker while building.  
4. Connect tools with the **host** port (5433) when the tool runs on the host; if the tool runs **in Docker**, use host IP or a shared Docker network + hostname `nexus-db`.  
5. App tables live under schema **`public`**.  
6. goose for schema; sqlc for queries; pgAdmin optional for inspection.

---

## Related docs

| Doc | Contents |
|---|---|
| [BACKEND.md](BACKEND.md) | Go layout, MERN map, chi/sqlc/goose |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Frontend + target backend diagram |
| [PLAN.md](../PLAN.md) | Phases and decided stack |
| [STATUS.md](STATUS.md) | What exists today |
