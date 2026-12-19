# Phase 3 — Step 3a: host agent + metrics

_Last updated: 2026-12-02 · Status: **built and verified on the dev PC** (Steps A–F ✅) · Step G (spare Linux PC) next_

> **Coming back later?** Read [How it works](#how-it-works-map-for-later) and [Progress / to-do](#progress--to-do) at the bottom first. Implementation plan: [superpowers/plans/2026-12-02-phase3-agent-metrics.md](superpowers/plans/2026-12-02-phase3-agent-metrics.md).

Roadmap parent: [PLAN.md](../PLAN.md) (Phase 3 list). Previous step: [PHASE2.md](PHASE2.md) (sites + resources). Local Docker / ports: [LOCAL_INFRA.md](LOCAL_INFRA.md). Go layout: [BACKEND.md](BACKEND.md).

---

## Why

Every Nexus page still shows inventory only. CPU, memory, disk and network are "coming in Phase 3". Step 3a makes one real Linux server report live metrics into Nexus, so:

- the resource detail page shows real charts instead of a placeholder;
- `last_seen_at` / "agent offline" become real;
- the next Phase 3 steps (alert rules → alerts → incidents → audit) have real data to fire on. PLAN.md's Phase 3 "done when" is *a real host reporting high CPU fires an alert*; this step delivers the "real host reporting" half.

**First target:** a spare Linux PC on the same LAN as the dev machine (`192.168.88.x`, API at `192.168.88.36:5000`). Real servers come later, so security is built properly now even though packaging stays simple.

## Goals

1. A small **agent** installed on a Linux host enrolls itself into a chosen site, shows up as a **pending** server, and after **Approve** reports metrics every **15 s**.
2. Metrics are stored in **TimescaleDB** with automatic roll-ups and retention.
3. The **resource detail page** shows current values and charts (1h / 24h / 7d / 30d).
4. The UI shows when an agent has **stopped reporting** (~1 min).
5. Each agent has **its own key**; one host can be revoked without touching others.

## Non-goals (this step)

- Alert rules, alerts, incidents, notifications (next Phase 3 steps).
- Process / service lists, logs, events.
- Windows agent (the Go code should not block it, but it isn't built or tested).
- Agent auto-update, a binary download endpoint, an install script served by the API.
- HTTPS / TLS termination (LAN only for now — **required before real servers**, see Constraints).
- Network devices / SNMP (Phase 4, Python adapters).
- CPU / memory columns on All Servers (optional follow-up, see Steps).

## Anti-goals (would make this a failure even if charts appear)

- One host can write metrics or inventory for **another** resource.
- Agent keys or enrollment tokens stored **in plain text** in the DB.
- The agent needs **root** or opens an **inbound port**.
- Metrics tables **grow forever** (no retention).
- The agent noticeably loads the host (target: < 1 % CPU, < 30 MB RAM).

## Constraints

- Agents connect **outward only** to the Nexus API (PHASE2 decision). Nexus never connects into a host.
- Go core stays the only API (`backend/core`); chi + sqlc + goose; Postgres/TimescaleDB in `nexus-db`.
- **The user runs goose** — migrations are written here, the command is handed over.
- Don't stop the user's API on :5000 during development; test on another port (e.g. `:5099`, `PORT=:5099`).
- No test suite in the repo (removed on purpose). Verify with scratch tests via `go test -overlay` (nothing written to the repo) and real runs.
- Before any real (non-LAN) server: HTTPS in front of the API (reverse proxy) and the agent refuses `http://` unless `--insecure-http` is set.

---

## Approaches considered

| | Approach | Trade-off |
|---|---|---|
| **A ✅ chosen** | **Own Go agent** (`backend/agent`, gopsutil, JSON over HTTP) | Enrollment, per-agent key, machine-ID de-dup, inventory and pending approval work exactly as designed; one static binary; Windows later is a build flag. Cost: we write ~few hundred lines of collection code. |
| B | Telegraf pushing JSON to our ingest | Mature collection, but knows nothing about enrollment/keys/inventory; per-host hand-written config containing a secret; still needs a helper for enrollment; another product to install/upgrade everywhere. |
| C | OpenTelemetry Collector (hostmetrics → OTLP) | Standard, useful for traces later, but our API would need OTLP (protobuf) ingest, large binary per host, same enrollment gap. |
| ✗ | Prometheus node_exporter | Server **pulls** from hosts → breaks "outward only". Dropped. |

Chosen by Claude (user handed over the "how"); can be revisited — the ingest API is plain JSON, so B/C could be bolted on later via an adapter.

---

## Turning on TimescaleDB

The `timescale/timescaledb:latest-pg16` image already **loads** the extension (`SHOW shared_preload_libraries` → `timescaledb`, version 2.32.1 available). It only has to be **enabled once per database**:

```sql
CREATE EXTENSION IF NOT EXISTS timescaledb;
```

That line goes in the first Step 3a migration (so every environment gets it via goose). Check afterwards:

```sql
SELECT extname, extversion FROM pg_extension WHERE extname = 'timescaledb';
```

What it gives us:

| Feature | Used for |
|---|---|
| **Hypertable** (`create_hypertable`) | `metric_points` is split into time chunks automatically; old chunks drop cheaply. |
| **Continuous aggregates** | Pre-computed 1-minute and 1-hour averages so 7d/30d charts are fast. |
| **Retention policies** (`add_retention_policy`) | Delete raw points after 7 days, 1-minute after 90 days, 1-hour after 1 year. |
| **Compression** (optional) | Compress raw chunks older than 1 day (~10× smaller). |

**Deployment assumption:** production runs the self-hosted `timescale/timescaledb` image (PLAN.md decision). Continuous aggregates, retention and compression are Timescale Community-licence features, not available on Apache-only builds or managed Postgres (RDS/Azure); moving there later would need a fallback for the roll-ups. _(Claude's call.)_

**goose gotcha:** goose wraps each migration in a transaction, but `CREATE MATERIALIZED VIEW … WITH (timescaledb.continuous)` **cannot run inside a transaction**. That migration must start with `-- +goose NO TRANSACTION`.

**sqlc gotcha:** sqlc reads `migrations/` as the schema. If it can't parse the Timescale-specific DDL (continuous aggregates, `SELECT create_hypertable(...)`), either keep that DDL in migrations sqlc can still parse, or query the aggregate views with hand-written pgx code. The builder decides once they see what sqlc accepts.

---

## Design

### How a server joins

```
Nexus UI (Site Detail → "Install agent")
   │ 1. create enrollment token (site, label, expires 24h default)  → shown ONCE
   ▼
Linux host:  sudo nexus-agent enroll --url http://192.168.88.36:5000 --token <TOKEN>
   │ 2. AgentService.Enroll (gRPC)  {token, machineId, inventory}   (was POST /agent/v1/enroll until 2026-12-12)
   ▼
Go API: token valid & not expired/revoked?
   ├─ live resource with external_id "machine:<machine-id>" exists?
   │    ├─ request also carries that resource's current agent key  → reuse, keep status, rotate key
   │    ├─ same site as the token (no old key)                     → reuse, rotate key, status → pending (re-approve)
   │    └─ different site (no old key)                             → 409 "machine already enrolled at <site>"
   └─ else create resource {kind: server, site: token's site, source: agent, status: pending}
   │ 3. returns {agentId, agentKey, resourceId, intervalSeconds: 15}   (key shown only here)
   ▼
Host stores key in /var/lib/nexus-agent/agent.key (0600) → systemd runs `nexus-agent run`
   ▼
Nexus UI: server appears in the site as "Pending approval" → Approve (already built)
```

- **Enrollment tokens are reusable until they expire** (default 24 h, max 7 d) or are revoked, so one token can enroll several hosts at a site. Stored hashed (SHA-256, same `hashToken` as sessions).
- **Agent key:** 32 random bytes, base64url, stored hashed. Sent as `Authorization: Bearer <key>` on every agent request. Re-enrolling the same machine revokes its previous key.
- **Machine identity:** `/etc/machine-id` → `external_id = "machine:<id>"` (PHASE2 convention). Reinstalling the agent on the same OS reuses the same resource and its history.
- **No silent takeover (anti-goal 1):** a token holder can't grab another host's resource by sending its machine-id. Re-enrolling keeps status only with proof (the old `agent.key`, which `enroll` sends if present); otherwise only within the token's site and the resource drops back to **pending** for a person to re-approve. Cloned VMs / golden images sharing a machine-id therefore surface as pending instead of fighting quietly. A different site → 409. _(Claude's call.)_
- **Attach to a hand-added server (user decision 2026-12-02):** the Install Agent dialog has an optional "Attach to existing server" picker (servers at that site without a live agent). A token created that way carries `resource_id`; enrolling with it fills in **that** resource instead of creating one: sets `external_id = machine:<id>`, `source` → `agent`, `last_seen_at`, and from then on the agent owns `hostname`, `ip` and the agent attributes; `name`, `environment`, `tags`, `status`, `vendor`, `model`, `site` stay as the person set them (status is not reset to pending — a person chose this server). An attach token is **single-use** (spent after one successful enroll) and is refused (409) if that resource already has a live agent or another live resource already has the same machine-id.
- **Deleted resources:** the key check (`authAgentKey`, was `requireAgent`) also checks the resource is live — a soft-deleted (or rejected) server's agent gets **401**. Re-enrolling that machine creates a **new** resource; the deleted one's metrics are not re-attached (they age out via retention). _(Claude's call.)_
- **Pending resources still receive metrics**, so history is already there when someone approves. (Revoked keys get 401.)

### Data model (new tables)

```sql
enrollment_tokens (
  id UUID PK, site_id UUID FK sites, label TEXT, token_hash TEXT UNIQUE,
  resource_id UUID FK resources NULL,   -- set = "attach to this existing server" (single host)
  expires_at TIMESTAMPTZ, revoked_at TIMESTAMPTZ NULL, uses INT DEFAULT 0,
  created_by UUID FK users, created_at TIMESTAMPTZ
)

agents (
  id UUID PK, resource_id UUID FK resources, key_hash TEXT UNIQUE,
  machine_id TEXT, version TEXT, enrolled_via UUID FK enrollment_tokens NULL,
  last_seen_at TIMESTAMPTZ NULL, revoked_at TIMESTAMPTZ NULL, created_at TIMESTAMPTZ
)
-- at most one live (non-revoked) agent per resource: partial unique index

metric_points (            -- hypertable on "time", 1-day chunks
  time TIMESTAMPTZ NOT NULL, resource_id UUID NOT NULL,
  name TEXT NOT NULL,       -- e.g. cpu.usage_pct
  device TEXT NOT NULL DEFAULT '',  -- mount point / interface, '' for host-wide
  value DOUBLE PRECISION NOT NULL
)
-- index (resource_id, name, device, time DESC)
-- no FK to resources (hypertable FKs are costly); resource_id comes from the authenticated agent

metric_points_1m, metric_points_1h   -- continuous aggregates: avg / min / max per bucket
```

**Narrow table** (one row per metric value) rather than one wide row per host: SNMP devices and new metrics later need no schema change. Volume is fine: ~25 series × 4/min ≈ 150k rows/day/host; 7 days raw ≈ 1M rows per host.

**Retention:** raw 7 d · 1-minute 90 d · 1-hour 1 year. Compression of raw chunks after 1 day: optional, builder's call.

### Metrics the agent sends (v1)

| Name | Device | Unit |
|---|---|---|
| `cpu.usage_pct` | — | % (agent computes from deltas) |
| `load.1`, `load.5`, `load.15` | — | load avg |
| `mem.used_pct`, `mem.used_bytes`, `mem.total_bytes` | — | %, bytes |
| `swap.used_pct` | — | % |
| `disk.used_pct`, `disk.used_bytes`, `disk.total_bytes` | mount point | %, bytes (real filesystems only; skip tmpfs/overlay/squashfs) |
| `net.rx_bps`, `net.tx_bps` | interface | bits/s (agent computes from deltas; skip `lo`, veth/docker bridges) |
| `uptime.seconds` | — | s |

Inventory (on start, then hourly or when it changes): hostname, OS name + version, kernel, CPU model + cores, total RAM, disks, primary IP + all IPs, MACs, agent version. Mapped onto resource fields (`hostname`, `ip`, `vendor`/`model` if DMI is readable, `attributes.os`, `attributes.kernel`, `attributes.cpuModel`, `attributes.cpuCores`, `attributes.memoryBytes`, …). **Ownership:** agent-owned fields (`hostname`, `ip`, and attributes `os`, `kernel`, `cpu*`, `memoryBytes`, `agentVersion`) are refreshed from every inventory report, so a person's edit to those is overwritten. `name`, `environment`, `tags`, `status`, `site`, `vendor`, `model` are set at enrollment (name = hostname) and never touched by the agent afterwards.

### Agent-facing API (no cookie; `/agent/v1/*`, outside `requireAuth`)

> **Replaced 2026-12-12 (live connections Step 3):** these REST routes are removed; agents ≥ 0.2.0 use the gRPC `AgentService` (`Enroll` + one `Connect` stream, see [How it works](#how-it-works-map-for-later)). The table is kept as history. The rules below (sizes, time window, unknown names, last-seen throttle) still apply to the stream.

| Endpoint | Auth | Purpose |
|---|---|---|
| `POST /agent/v1/enroll` | enrollment token in body | Register; returns `{agentId, agentKey, resourceId, intervalSeconds}` |
| `POST /agent/v1/metrics` | `Bearer agentKey` | Batch: `{samples: [{time, values: [{name, device, value}]}]}` |
| `PUT /agent/v1/inventory` | `Bearer agentKey` | Inventory snapshot (see above) |

Rules: body ≤ 1 MB; ≤ 5000 values per request; reject points > 5 min in the future or older than ~~7 days~~ **25 h** (changed 2026-12-09, live connections Step 1: the agent buffer holds ≤ 24 h); unknown metric names accepted (stored as-is, names limited to `[a-z0-9._]`, ≤ 64 chars). Every authenticated call updates `agents.last_seen_at` and `resources.last_seen_at` (at most once per 10 s per agent). Versioned path because agents in the field upgrade slowly.

### Admin API (cookie auth, like the rest)

| Endpoint | Purpose |
|---|---|
| `POST /api/sites/:id/enrollment-tokens` | Create token (label, expiresIn, optional `resourceId` to attach) → returns the token **once** |
| `GET /api/sites/:id/enrollment-tokens` | List (no secrets): label, expires, uses, revoked |
| `DELETE /api/enrollment-tokens/:id` | Revoke |
| `GET /api/resources/:id/agent` | Agent info: version, enrolled at, last seen, revoked? |
| `DELETE /api/resources/:id/agent` | Revoke the agent's key (host gets 401 until re-enrolled) |
| `GET /api/resources/:id/metrics?names=&from=&to=&step=` | Series for charts. Source picked by range: ≤ 6 h raw (bucketed), ≤ 7 d `_1m`, else `_1h`. Response `{series: [{name, device, points: [[iso, value], …]}]}` |
| `GET /api/resources/:id/metrics/latest` | Latest value per (name, device) — for the "current" cards |

### The agent program (`backend/agent`, separate Go module)

- Separate module so collection libraries stay out of the API binary. The only coupling is the protobuf contract in `backend/proto` (`nexus/agent/v1/agent.proto`); until 0.2.0 it was the JSON contract above.
- Commands: `nexus-agent enroll --url … --token …` · `nexus-agent run` · `nexus-agent install-service` (writes systemd unit + `nexus-agent` user) · `nexus-agent version`.
- Files: `/etc/nexus-agent/config.yaml` (url, interval override) · `/var/lib/nexus-agent/agent.key` (0600, owned by `nexus-agent`) · `/var/lib/nexus-agent/state.json` (agentId, resourceId).
- Runs as unprivileged user `nexus-agent` (reading `/proc`, `/sys`, `statfs` needs no root). Enroll + install-service need `sudo` once.
- Loop: every 15 s collect → disk buffer → send. ~~10 minutes in memory~~ replaced by the disk buffer (0.1.2) and the gRPC stream (0.2.0), see [How it works](#how-it-works-map-for-later). API down: retry with backoff (1 s → 60 s), send in order when back. Key refused → log loudly, retry every 60 s, reread the key file meanwhile (a revoked or deleted host shouldn't spin).
- Collection via `github.com/shirou/gopsutil/v4`.
- Build: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o nexus-agent ./cmd/nexus-agent` → copy to the host with `scp`.
- Logs to stdout → journald (`journalctl -u nexus-agent`).

### Frontend

- **Site Detail → "Install Agent"** dialog (also reachable from a hand-added server's detail page, pre-filled to attach): create a token (label, expiry, optional "Attach to existing server") → shows the token once plus copy-paste commands (`scp` binary, `sudo ./nexus-agent enroll …`, `sudo ./nexus-agent install-service`). Below: list of tokens with revoke.
- **Resource detail page** (`/infrastructure/resources/[id]`) — replaces the "Monitoring" placeholder:
  - range picker 1h · 24h · 7d · 30d; auto-refresh every 15 s on 1h;
  - current-value cards: CPU %, memory %, fullest disk %, network in/out;
  - charts (Recharts): CPU %, memory %, network rx/tx, disk used % per mount;
  - **Agent** panel: version, enrolled, last report, "Revoke key" (with confirm).
- **Offline indicator:** computed in the frontend from `lastSeenAt` for `source = agent` resources: no report for > 60 s → "Agent offline" badge next to the status (detail page, tables). The manual `status` column is left alone; the alert evaluator (next step) will own status changes.
- Reuse the chart look from the mock Server Details page where it fits (don't copy its mock data).

---

## Steps (each small enough to verify on its own)

| # | Work | Verify | Status |
|---|---|---|---|
| A | Migration: `CREATE EXTENSION timescaledb`; `metric_points` hypertable + index; continuous aggregates (`NO TRANSACTION`); retention | User runs goose; `\dx` shows timescaledb; insert/select in a rolled-back tx | ✅ 2026-12-02 |
| B | Migration: `enrollment_tokens`, `agents`; sqlc queries | Rolled-back tx tests | ✅ 2026-12-02 |
| C | Agent API: `/agent/v1/enroll`, `/metrics`, `/inventory` + `requireAgent` middleware | Scratch tests via overlay; curl against API on `:5099` | ✅ 2026-12-02 |
| D | Admin API: tokens create/list/revoke; agent info/revoke; metrics query + latest | Scratch tests; curl | ✅ 2026-12-02 |
| E | `backend/agent`: collect, enroll, run loop, buffer, install-service | Run on the dev PC against `:5099`; data appears in `metric_points` | ✅ 2026-12-02 (install-service not run on the dev PC) |
| F | Frontend: Install Agent dialog; resource detail charts + agent panel; offline badge | Browser against restarted `:5000` | ✅ 2026-12-02 |
| G | Deploy to the spare Linux PC (scp + enroll + systemd); end-to-end check | See "Done when" | ✅ 2026-12-07 (VM `testserver`) |
| (opt) | All Servers: CPU / memory columns from `/metrics/latest` | Browser | ⬜ optional |

## Done when

**Step G (2026-12-05 → 12-07): all eight pass** on the VM `testserver` (192.168.122.212, Ubuntu 26.04, 2 vCPU, agent 0.1.1 under systemd, API `:5000`). Check 8 is proven as far as possible today (all retention/refresh jobs exist and ran with `Success`); the real deletion is checked on 2026-12-11 (see to-do).

- [x] 1. On the spare PC, `sudo nexus-agent enroll …` + `install-service` → the PC appears in the chosen site as **Pending approval** with correct hostname, OS, CPU, RAM and IP. _(dev PC: ✅ pending, hostname/IP/OS/kernel/CPU/RAM correct; install-service not yet run anywhere)_
- [x] 2. **Approve** → the detail page shows CPU/memory/disk/network charts that move within ~15 s of load on the PC (`stress`/`yes > /dev/null`). _(dev PC: ✅ charts drawing live data)_
- [x] 3. Stop the agent (`systemctl stop nexus-agent`) → "Agent offline" within ~1 min; start it → back online. _(dev PC: ✅ badge after 56 s)_
- [x] 4. Stop the API for 2–3 minutes, restart it → the gap fills in from the agent's buffer. _(unit-tested only)_
- [x] 5. Revoke the agent's key → the agent logs 401 and stops sending; re-enroll → same resource, history kept. _(dev PC: ✅ 401 logged, re-enroll kept the resource and all 204 points; running agent picked up the new key by itself)_
- [x] 6. Reinstall/re-enroll the same PC → **no duplicate** resource. _(dev PC: ✅)_
- [x] 7. Add a server by hand, then install the agent with "Attach to existing server" → the same entry becomes agent-managed (no second entry), name/tags kept. _(API-tested only)_
- [x] 8. After the retention windows, old raw data is gone (check with `timescaledb_information.jobs`). _(policies exist: 7 d / 90 d / 365 d)_

## Left to the builder

- Exact chart styling and colours (follow existing Recharts panels).
- gopsutil details (which filesystems/interfaces to skip beyond the rules above).
- Whether to enable compression now.
- How to make sqlc and the Timescale DDL coexist (see gotcha).
- Buffer data structure, backoff jitter.
- Key-file ownership when `enroll` runs before `install-service` creates the `nexus-agent` user (e.g. install-service chowns, or enroll creates the user).
- Cleaning up the test resource created when the dev PC enrolls against `:5099` (shared DB).

---

## How it works (map for later)

**One sentence:** a small Go program (`nexus-agent`) on each Linux host swaps a one-time enrollment token for its own key, then keeps one gRPC stream open to the Go API and sends a sample every 15 s over it; the API stores them in a TimescaleDB table that the resource detail page charts.

```
Site Detail → Install Agent ──POST /api/sites/:id/enrollment-tokens──► token (shown once, stored hashed)
host: nexus-agent enroll --token … ──gRPC AgentService.Enroll──► agent key (stored hashed) + pending server
host: nexus-agent run (systemd) ──one gRPC stream AgentService.Connect (Bearer key, same port as REST)──►
        Hello{version} → agents.version
        Inventory (on connect, then on change / hourly) → resources.hostname/ip/attributes
        Batch{seq, samples} ──► metric_points ──► Ack{seq, accepted, duplicates, dropped} ──► agent deletes them from its buffer
        SetLive{2, 60} (while a 1h watcher exists) ──► agent LiveSample every 2 s ──► hub only (never stored)
browser: resource detail ──GET /api/resources/:id/metrics?names&from&to──► raw (≤6 h) · 1m (≤7 d) · 1h
browser: one WatchMetrics stream per tab (Connect) ──► stored batches + LiveSample → 1h chart / cards
```

| Where | What lives there |
|---|---|
| `backend/core/migrations/20261203090000_timescale_metrics.sql` | Turns on TimescaleDB; `metric_points` hypertable; raw retention 7 d |
| `backend/core/migrations/20261203090100_metric_aggregates.sql` | `metric_points_1m` / `_1h` roll-ups (NO TRANSACTION), retention 90 d / 365 d |
| `backend/core/migrations/20261203100000_create_agents.sql` | `enrollment_tokens`, `agents` |
| `backend/core/migrations/20261209090000_metric_points_unique.sql` | Unique index `metric_points_series_key` (no duplicate points); roll-up refresh windows 26 h (1m) / 27 h (1h) so late points reach every chart |
| `backend/core/internal/db/queries/{enrollment,agents,metrics}.sql` | All SQL; security rules live here too (single-use attach spend, site guards, live-only key lookup) |
| `backend/core/internal/api/agent_enroll.go` | Enroll decision tree (attach / reuse with proof / back to pending / 409 / new) in one transaction |
| `backend/proto/` (own Go module) | `nexus/agent/v1/agent.proto` + generated Go in `gen/` (`buf generate`); used by core and agent via `replace` |
| `backend/core/internal/api/agent_grpc.go` | gRPC `AgentService`: `Enroll`, the `Connect` stream (Hello → version, Batch → Ack, Inventory), key recheck every 60 s |
| `backend/core/internal/api/agent_hub.go` | Open streams per resource; revoke / delete / re-enroll close them at once; `pokeDetail` |
| `backend/core/internal/api/trouble_hub.go` | Wanted + rolling-hour credit for `SetStoreDetail` while alerts fire |
| `backend/core/internal/api/agent_auth.go` | `authAgentKey` (key → agent + resource), last-seen throttle (10 s) |
| `backend/core/internal/api/agent_ingest.go` | Sample validation + insert (duplicates skipped), inventory cleaning, string caps |
| `backend/core/internal/api/enrollment_tokens.go` | Admin: tokens, agent info / revoke |
| `backend/core/internal/api/metrics_query.go` | Chart API, source + step choice (`pickMetricSource`) |
| `backend/core/internal/api/metric_hub.go` | In-memory fan-out of stored batches + live samples to open `WatchMetrics` streams |
| `backend/core/internal/api/metrics_watch.go` | Connect `MetricsService.WatchMetrics` (cookie auth); watchers → `SetLive` renewals |
| `backend/core/internal/api/timings.go` | `GET /api/config/timings` — intervals from root `.env` (one source for core + UI) |
| `backend/proto/` `nexus/metrics/v1/metrics.proto` | Browser live stream messages (`WatchMetricsRequest` / `Response`) |
| `backend/agent/` (own Go module) | `cmd/nexus-agent` CLI · `internal/collect` (gopsutil) · `buffer` (disk, 24 h / 50 MB, JSON lines) · `client` (gRPC: enroll, stream, polite close) · `runner` (15 s sampler + sender + live sampler + **store-detail** sampler, ack before delete, backoff, key reread) · `service` (systemd) · `config` · `wire` (types ↔ protobuf) |
| `frontend/src/lib/agents-api.ts`, `hooks/useAgents.ts`, `hooks/useMetrics.ts` | API calls + React Query hooks |
| `frontend/src/lib/metrics-stream.ts`, `hooks/useTimings.ts`, `config/timings.ts` | Connect WatchMetrics client; timings defaults + React Query |
| `frontend/src/components/providers/live-metrics-provider.tsx` | One WatchMetrics stream per tab; merges into metrics cache; page activity / idle |
| `frontend/src/components/agents/install-agent-dialog.tsx` | Install Agent dialog |
| `frontend/src/components/resources/{resource-monitoring,agent-panel}.tsx` | Charts / cards, update-rate label, agent panel |
| `frontend/src/utils/metricStats.ts` | Ranges, chart rows, formatters, `isAgentOffline` |

**Rules worth remembering**
- The server id for metrics always comes from the agent's key, never from the request body.
- Re-enroll keeps the server's status only if the agent proves itself with its old key; otherwise the server goes back to **pending**. Another site's machine → 409.
- Attach tokens are single-use, and can't be created while the server already has an agent or an unused attach token.
- A deleted server's agent gets 401. Re-enrolling that machine creates a new server.
- "Agent offline" is computed in the browser (no report for > 60 s). The `status` column stays manual until the alert evaluator (Step 3b).
- Pages with agent-managed servers refresh every 15 s; manual-only pages don't poll.
- **No duplicate points** (2026-12-09): a point is unique by resource + name + device + time. Ingest inserts with `ON CONFLICT DO NOTHING`, so a resend after a lost reply is skipped; the reply says `{accepted, duplicates, dropped}`. Points older than 25 h are dropped; the roll-ups re-check the last 26 h / 27 h, so anything accepted shows in 24h/7d/30d (within ~1 min / ~30 min).
- **Disk buffer** (agent 0.1.2, 2026-12-10): every sample is written to `/var/lib/nexus-agent/buffer/` before it is sent, so an API outage, agent restart or VM reboot loses nothing. Layout: `seg-<n>.jsonl` (one sample per line, times in whole ms), `acked` (`seg-….jsonl 224` = the first 224 lines of that segment are confirmed by the API), `lock` (flock: only one agent per folder). Keeps ≤ 24 h / 50 MB, oldest dropped first. On start the journal says `buffer: N samples pending from previous run`. If the disk fails, the agent keeps sending live without the buffer. Look inside: `sudo sh -c 'ls -la /var/lib/nexus-agent/buffer; tail -n 1 /var/lib/nexus-agent/buffer/seg-*.jsonl; cat /var/lib/nexus-agent/buffer/acked'` (run the glob inside `sudo sh -c`: the folder is not readable by your user).

- **Agent stream** (agent 0.2.0, 2026-12-11; 0.2.1 2026-12-12): one gRPC bidirectional stream per agent on the API's normal port (HTTP/1.1 + unencrypted HTTP/2 "h2c"). A sample leaves the buffer only after the core's **ack** for its batch (stored or skipped as duplicate); no ack within 30 s → stream ended, batch resent later. A batch the core rejects (bad data) is acked as rejected and dropped, never resent. Batches stay under 900 KB (the core reads at most 1 MiB). **Revoke, delete or re-enroll closes the open stream within ~2 s** (hub), and the core rechecks the key every 60 s anyway. HTTP/2 pings on both sides (every 20 s, 15 s to answer) notice a dead peer; the journal/core log says `timeout waiting for PING response`. On stop the agent half-closes the stream, so the core logs `closed by the agent` (not `canceled`). The agent reports its version in Hello, so `agents.version` follows an in-place upgrade.
- **Live sampler** (agent 0.3.0, 2026-12-14 / VM ✅ 2026-12-15): while a browser watches the 1h chart, the core sends `SetLive{2, 60}` on the agent stream (renewed about every 30 s while watchers remain). The agent runs a **second** collector every 2 s and sends `LiveSample` (no seq, no ack, **never** written to the disk buffer / `metric_points`). Stops on `SetLive{0}`, when the TTL expires (~60 s without renewal), or when the stream drops. Older agents ignore `SetLive` and keep reporting at 15 s only.
- **`cpu.max`** (agent 0.4.0, Step 4b): always-on internal 2 s CPU probes (not stored). Each 15 s sample sends `cpu.usage_pct` (average) **and** `cpu.max` (peak of those probes). One extra `metric_points` row per 15 s; charts show a light “CPU max” line so short spikes keep height after reload / on 24h+.
- **Trouble 2 s detail** (agent 0.5.0, Step 3b Piece 4): while a resource has open (firing/acked) alerts, core sends `SetStoreDetail` on the agent stream; the agent’s own detail collector samples every 2 s and **stores** via Batch (disk buffer). Caps: ~15 min continuous TTL renewals + rolling-hour credit. Resolve / silence / budget → `store detail off` → back to 15 s only. Live `SetLive` (browser watch) stays separate and is never stored.
- **Browser live stream** (Step 4, 2026-12-15): one Connect `WatchMetrics` stream **per browser tab** (cookie session). Who counts as watching: resource detail open on the **1h** range, tab visible, and user active in the last 10 min (`PAGE_IDLE_MS`); background / idle / leave page / non-1h range → Unwatch. Empty heartbeats about every 20 s; browser treats the stream as stalled after ~45 s without a message. Live samples update the 1h chart and current-value cards only; 15 s REST poll is the fallback when the stream is unhealthy. Timings come from root `.env` via `GET /api/config/timings`.
- **Browser connection budget (HTTP/1.1):** on plain `http://` the browser usually allows only ~**6** connections at once to the same host:port. Each open resource tab holds one long-lived `WatchMetrics` stream, so several live tabs can fill that budget and make other API calls (lists, login refresh, charts) queue. Local `:5000` over HTTP shows this; **HTTPS with HTTP/2** multiplexes many requests on one connection and mostly removes the limit. Prefer HTTPS+HTTP/2 in front of the API for any real (non-LAN) deploy.
- **TLS / reverse proxy later:** anything put in front of the API must pass HTTP/2 (h2c or HTTPS with HTTP/2) to the core and must not buffer streams, or the agent stream breaks.

**How we tested (no tests in the repo, on purpose):** scratch Go tests run with `go test -overlay <json>` from the session scratchpad; DB tests use a `T3-…` throw-away site and clean up after themselves. Test API runs on `:5099` (`PORT=:5099`).

## Install the agent on a Linux host

1. Build on the dev PC: `cd backend/agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=0.5.0" -o nexus-agent ./cmd/nexus-agent` (current: **0.5.0**)
2. Nexus UI → Server Sites → pick the site → **Install Agent** → Create Token (optionally "Attach to existing server"). Copy the commands shown.
3. `scp nexus-agent <user>@<host>:~`
4. On the host: `sudo ./nexus-agent enroll --url http://192.168.88.36:5000 --token <TOKEN> --insecure-http`
5. On the host: `sudo ./nexus-agent install-service` (creates user `nexus-agent`, copies the binary to `/usr/local/bin`, starts the systemd unit).
6. Check: `systemctl status nexus-agent` · `journalctl -u nexus-agent -n 20`. The server appears as **Pending approval** → Approve.

Files on the host: `/etc/nexus-agent/config.yaml` · `/var/lib/nexus-agent/agent.key` (0600) · `/var/lib/nexus-agent/state.json` · `/var/lib/nexus-agent/buffer/` (unsent samples).

**Upgrade the agent** (no re-enroll; key, config and buffer stay):
```
cd backend/agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=<x.y.z>" -o nexus-agent ./cmd/nexus-agent
scp nexus-agent <user>@<host>:~
ssh -t <user>@<host> 'sudo install -m 0755 ~/nexus-agent /usr/local/bin/nexus-agent && sudo systemctl restart nexus-agent && /usr/local/bin/nexus-agent version'
```
Use `ssh -t` for any command with `sudo` (otherwise: `sudo: A terminal is required`).
**0.1.x agents no longer work** (the REST routes are gone since 2026-12-12): upgrade them to ≥ 0.2.0 as above; key, config and buffer carry over.
**Enroll on the right machine:** run `enroll` on the host itself (or through `ssh -t <user>@<host> '…'`). An attach token works from any machine, so running it on the dev PC moves the server onto the dev PC (happened 2026-12-12, see to-do).
**Before any real (non-LAN) server:** put HTTPS in front of the API and drop `--insecure-http`.

## Progress / to-do

**Done (2026-12-02)**
- [x] A–F built, each reviewed by a separate reviewer; all review findings above "minor" fixed.
- [x] Browser check on `:5000`: token create/copy (works on plain http)/list/revoke, live charts and cards, agent panel, revoke key → 401 → offline badge (56 s), re-enroll → same server and history, no badge for manual servers. Test rows deleted.

**Done (2026-12-07)**
- [x] **Step G:** VM `testserver` enrolled by attach token onto "TESTING SERVER"; all 8 "Done when" checks pass. Found and fixed: agent panel kept a stale "No agent installed" after a re-enroll done on the host (agent query now polled every 15 s).

**Done (2026-12-12)**
- [x] **Live connections Step 3: agent ↔ API on one gRPC stream** ([plan](superpowers/plans/2026-12-10-live-connections-step3-agent-grpc.md)). Agent 0.2.0 → 0.2.1 on `testserver`, REST `/agent/v1/*` removed. VM checks (2026-12-11/12), 0 duplicate points throughout: API stopped ~3 min → no gap; network cut 2 min (iptables) → stream ended after 30 s (ack timeout), no gap; agent stop/start → gap only while stopped, back at once; VM reboot → back at boot, no gap; revoke → `agent key rejected` within ~2 s, no new points; re-enroll without restart → key picked up in 24 s, same resource, the 21 min of samples held while revoked were all sent; `yes` → CPU chart ~50 %; memory 19–20 MB. In-place upgrade 0.2.0 → 0.2.1: panel shows 0.2.1, core logs `closed by the agent`. Final review fixes → **0.2.2**: strings that aren't valid UTF-8 (hostname, mount point, firmware vendor/model) are cleaned before protobuf (one bad byte made every stream fail and nothing was sent); the ack timeout now also frees a stream whose first batch hangs in the core. Step G checks 1 and 7 not repeated on the VM (enroll over gRPC was tested in scratch tests). Step 2 review items done: #3 buffer recovers from a deleted/short segment, #4 buffer open retried every 60 s.

**Done (2026-12-15)**
- [x] **Live connections Step 4: browser live metrics** ([plan](superpowers/plans/2026-12-12-live-connections-step4-browser-live.md)). Connect `WatchMetrics` + hub; agent **0.3.0** live sampler (`SetLive` / `LiveSample`, never stored); frontend one stream per tab + rate label; timings from root `.env` via `GET /api/config/timings`. VM `testserver` upgraded 0.2.2 → 0.3.0. Done-when: `yes` → 1h CPU in ~2–3 s; WatchMetrics stream with no 15 s metrics poll while live; `metric_points` stayed on the 15 s cadence (avg gap 15 s, 0 sub-10 s gaps, 0 duplicates) while watching; background → `live sampling off` + paused label; stop `:5000` → live off + agent offline, restart → reconnect, buffer flushed, page recovered; unauth WatchMetrics → 401; 24h → `live sampling off` / `Updating every 15 s`; labels matched live / updating / paused / recovering. Final review 2026-12-15: path OK; **2 Important + 8 Minor** parked in that plan (Task 7 Step 2) — fix Important before 4b.

**Next**
- [ ] **Retention.** ✅ Raw part checked 2026-12-12: job 1000 ran 7× with `Success`; raw chunks up to 2026-12-04 are gone, oldest raw chunk is 2026-12-05 (kept until it is fully older than 7 days). The roll-ups have nothing before 2026-12-05 08:33 either, but nothing older exists anywhere (the first point still stored is 2026-12-05 08:33:01; earlier test data was deleted by hand, and the roll-up refresh then removed its buckets), so they haven't had to keep anything yet. **Still to check, after 2026-12-13 05:23 UTC (10:23 PKT, job 1000's next run):** `SELECT 'raw' t, count(*) FROM metric_points WHERE time < '2026-12-06' UNION ALL SELECT '1m', count(*) FROM metric_points_1m WHERE bucket < '2026-12-06' UNION ALL SELECT '1h', count(*) FROM metric_points_1h WHERE bucket < '2026-12-06';` → raw **0** (was 20458 on 12-12), 1m still **5163**, 1h still **84**. Then 7d/30d charts must still show Dec 5.
- [x] **Before 3b: live connections**, one step at a time, each tested — design: [2026-12-07-live-connections-design.md](superpowers/specs/2026-12-07-live-connections-design.md) (approved 2026-12-09). (1)–(4) ✅; **(4b)** ✅ 2026-12-17 agent **0.4.0** on VM (`cpu.max` peaks above average, e.g. ~50% vs ~13% in one 15 s window); (5+) more live streams, then the browser terminal (WebSocket) — still open, can follow 3b.
- [ ] **Step 3b:** alert rules → alerts — [design](superpowers/specs/2026-12-17-step3b-alert-rules.md) (approach A, 2026-12-17).
  - [x] **Piece 1:** rules table + `/api/alert-rules` CRUD — [plan](superpowers/plans/2026-12-17-step3b-piece1-alert-rules-crud.md) — done 2026-12-17 (owner DIY; curl Done-when pass). Note: fill migration SQL **before** first `goose up` (empty Up left a version row with no table; fixed with `down` then `up`).
  - [x] **Piece 2:** alerts table + evaluator + `GET /api/alerts` — [plan](superpowers/plans/2026-12-17-step3b-piece2-alerts-evaluator.md) — done 2026-12-18 (owner DIY; VM `cpu.max` > 50 fired then resolved via curl).
  - [x] **Piece 3:** Alerts API + Alerts page off mocks — [plan](superpowers/plans/2026-12-18-step3b-piece3-alerts-ui.md) — done 2026-12-18 (curl ack/silence/resolve; browser shows TESTING SERVER / VM CPU max high).
  - [x] **Piece 3b:** Alert Rules page off mocks — [plan](superpowers/plans/2026-12-18-step3b-alert-rules-ui.md) — done 2026-12-18 (approach A; browser + create UI; disk `device` eval fix).
  - [x] **Piece 4:** Trouble 2 s detail storage — [design](superpowers/specs/2026-12-19-step3b-piece4-trouble-detail.md) · [DIY plan](superpowers/plans/2026-12-19-step3b-piece4-trouble-detail.md) — done 2026-12-19 (approach A; agent **0.5.0**; core `SetStoreDetail` + trouble hub; VM ~2 s `metric_points` while firing, ~15 s after off).
  - [x] **Incidents API (thin v1):** [design](superpowers/specs/2026-12-19-step3b-incidents-api.md) · [plan](superpowers/plans/2026-12-19-step3b-incidents-api.md) — done 2026-12-19 (`incidents` + links + timeline; `/api/incidents`; `useIncidents` off mocks; Alerts → Create incident).

**Small issues left on purpose (fix when convenient)**  
Also tracked in [BACKLOG.md](BACKLOG.md) (find → write → fix one at a time).
- [x] **Step 4 review leftovers** (full list in [step4 plan Task 7](superpowers/plans/2026-12-12-live-connections-step4-browser-live.md) · [BACKLOG.md](BACKLOG.md)): Important ✅ + Minors #3–#10 ✅ (2026-12-16/17).
- [x] **Auth login leaks DB connection details** when Postgres is down — fixed 2026-12-16 (`could not sign in` to client; real error logged). See [BACKLOG.md](BACKLOG.md).
- [ ] Charts draw a straight line across time with no data (e.g. VM off Dec 7→9 shows as a long diagonal on 7d; again 2026-12-12 on 1h across a 4 min gap). Should leave a gap instead.
- [ ] Attach token takes over a server from **any** machine without a warning (2026-12-12: an enroll run on the dev PC moved TESTING SERVER's hostname, inventory and charts to the dev PC; fixed by hand: revoke, delete the points, re-enroll on the VM). Idea: warn or ask when the enrolling hostname / machine differs from the server's.
- [ ] TESTING SERVER still shows the dev PC's old network cards (`eno1`, `vnet0`, …) and disk history from before the VM took over (Dec 4–5). Ages out with retention, or delete those rows.
- [ ] Server Details panel shows `ips`, `macs`, `disks` as raw JSON and labels like "Ips" / "Cpu Cores" — needs nicer formatting / labels.
- [ ] Seed servers have `source = agent`, so they show "Agent offline" (true, no agent reports for them). Change the seed to `manual` or leave it.
- [ ] Agent: key file written in place (not temp+rename); `useradd` without `--user-group`; HTTP client follows redirects (could forward the key); systemd has no `StartLimitIntervalSec`; re-running `install-service` doesn't restart the service.
- [ ] Agent: main IP can be a VPN interface (`wg0`, `tun0`); network card sums docker/veth traffic if present.
- [ ] API: device names aren't control-character-cleaned (NUL → 500); token create response lacks `Cache-Control: no-store`.
- [ ] UI: one-time token stays in React Query memory ~5 min after the dialog closes; Esc while a token is being created loses its secret.
- [ ] Optional: CPU / memory columns on All Servers.
- [ ] Agent stream (final review 2026-12-12, minor): a batch that arrives in the milliseconds between a revoke's DB commit and the stream close is still stored (strict fix: make the insert check the key is live). A NUL byte in a device name makes the insert fail → `Unavailable` → the agent resends the same batch forever (reject it in validation instead, so it is acked as rejected). `nextFit` could loop if a batch holds zero-value samples plus one oversized value (not reachable with the current collector). `lastTouch` (last-seen throttle map) never forgets old agent ids.
