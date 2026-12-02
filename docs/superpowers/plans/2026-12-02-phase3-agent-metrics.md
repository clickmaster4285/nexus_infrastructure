# Phase 3 · Step 3a — Host Agent + Metrics Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Go agent on a Linux host enrolls into a site, appears as a pending server, and reports metrics every 15 s into TimescaleDB. The resource detail page then charts those metrics and shows when the agent stops reporting.

**Architecture:** The Go core (`backend/core`) gains three things: an agent-facing API (`/agent/v1/*`, Bearer per-agent key), admin endpoints (enrollment tokens, agent info, metric queries), and Timescale storage (one narrow hypertable plus 1-minute and 1-hour continuous aggregates). A separate Go module (`backend/agent`) uses gopsutil to collect metrics and keeps 10 minutes of samples in memory if the API is down. The frontend adds an Install Agent dialog, monitoring charts and an agent panel, and an "Agent offline" badge.

**Tech Stack:** Go 1.27 · chi · sqlc (pgx/v5) · goose · Postgres 16 + TimescaleDB 2.32 · gopsutil/v4 · Next.js 16 / React 19.3 / TS 7 · React Query · Recharts 3.

**Spec:** [docs/PHASE3.md](../../PHASE3.md) (approved 2026-12-02). Read it alongside this plan.

## Global Constraints

- **The user runs goose.** Write the migration, then stop and hand over the command: `cd backend/core && goose -dir migrations postgres "$DATABASE_URL" up`. Never run `goose up/down` yourself.
- **Don't touch the user's API on :5000.** Run the test server with `cd backend/core && PORT=:5099 go run ./cmd/server`. Stop it by PID (`ss -ltnp | grep 5099`), never with `pkill -f`. When the API needs restarting, ask the user to restart :5000.
- **No test suite in the repo.** Tests live in the scratchpad and run through `go test -overlay`. The overlay JSON maps `<repo>/backend/core/internal/<pkg>/zz_p3_<topic>_test.go` (or the same path under `backend/agent/...`) to the scratch file.
  - Scratchpad: `/tmp/claude-1000/-home-dev-04-projects-NexusInfra/5b2a0772-7083-4eeb-8367-1183bbbbbf77/scratchpad/p3/`.
  - DB tests load `godotenv.Load("../../../../.env")` (the repo root `.env`) and either roll back their transaction or hard-delete what they created in `t.Cleanup`.
  - Test sites use code `T3-<8 random hex>`, so they never collide with real data.
- **Don't delete files.** List them for the user to delete.
- **The user commits.** Each task ends with a ready-to-paste commit message (the why included), not with `git commit`.
- **Frontend gate:** `cd frontend && npm run typecheck` passes before handing over a commit message that touches `frontend/`.
- **CRLF files stay CRLF.** Check with `file <path>` before editing. New files may be LF.
- **Spec values to copy exactly:**
  - interval **15 s**
  - agent buffer **10 min**, backoff **1 s → 60 s**
  - token expiry default **24 h**, max **7 d (168 h)**
  - body **≤ 1 MB**, **≤ 5000** values per request
  - point time window **now − 7 d … now + 5 min**
  - metric names `^[a-z0-9._]{1,64}$`
  - `last_seen_at` touched **at most once per 10 s** per agent
  - retention: raw **7 d**, 1-minute **90 d**, 1-hour **365 d**
  - query sources: **≤ 6 h raw**, **≤ 7 d `_1m`**, otherwise `_1h`
  - offline after **> 60 s** with no report
- **Agent-owned fields** (overwritten by every inventory report): `hostname`, `ip`, and the attributes `os`, `kernel`, `cpuModel`, `cpuCores`, `memoryBytes`, `agentVersion`, `ips`, `macs`, `disks`. Everything else (`name`, `environment`, `tags`, `status`, `site_id`, `vendor`, `model`) the agent never touches after the resource is created.
- **Icons:** `lucide-react` only. **Charts:** Recharts, styled like `components/servers/server-details-dashboard.tsx`. **Hooks** keep the React Query pattern from `hooks/useResources.ts`.

## Review Focus

1. **The host clock is wrong** (e.g. 10 min ahead). The API drops the out-of-window points, answers `200 {"accepted":0,"dropped":N}`, and the agent logs a clock warning. It must never get stuck resending a batch the API will always refuse. → Task 4 test `TestMetricsDropsOutOfWindow`, Task 8 handles `dropped > 0`.
2. **Two hosts enroll with the same attach token at once.** Exactly one wins and the other gets 401. → Task 3 test `TestEnrollAttachTokenSingleUse`.
3. **A machine whose old resource was soft-deleted re-enrolls.** A new pending resource is created: no unique-violation 500, no resurrecting the old row. → Task 3 test `TestEnrollAfterResourceDeleted`.
4. **Someone renames an agent-managed server, then the next inventory arrives.** `name`, `tags`, `status` and `environment` keep the person's values; `hostname` and `ip` follow the host. → Task 4 test `TestInventoryKeepsPersonFields`.
5. **A chart is asked for a resource with no data yet, or for a nonsense range.** No data → `{"series":[]}` (never `null`), and the UI says "Waiting for the first report". `from ≥ to`, a range over 400 days, or a bad timestamp → 400. → Task 6 test `TestMetricsQueryEmptyAndBadRange`, Task 10 empty state.

Accepted (not tested): if a request times out after the API stored it, the agent resends it and those points are stored twice. Averages barely move, and no unique index is added (it would rule out COPY).

---

## File Structure

**backend/core (modify / create)**

| File | Responsibility |
|---|---|
| `migrations/20261203090000_timescale_metrics.sql` | Enable the extension; `metric_points` hypertable, index, raw retention |
| `migrations/20261203090100_metric_aggregates.sql` | `NO TRANSACTION`: `metric_points_1m`/`_1h` caggs, refresh and retention policies |
| `migrations/20261203100000_create_agents.sql` | `enrollment_tokens`, `agents` |
| `internal/db/queries/enrollment.sql` | Token queries |
| `internal/db/queries/agents.sql` | Agent and agent-resource queries |
| `internal/db/queries/metrics.sql` | COPY insert, series queries, latest |
| `internal/api/agent_auth.go` | `newAgentKey`, `requireAgent`, `agentFromContext`, the touch throttle |
| `internal/api/agent_enroll.go` | `POST /agent/v1/enroll` |
| `internal/api/agent_ingest.go` | `POST /agent/v1/metrics`, `PUT /agent/v1/inventory`, `agentInventory` type |
| `internal/api/enrollment_tokens.go` | Admin token create/list/revoke; agent info/revoke |
| `internal/api/metrics_query.go` | `GET /api/resources/{id}/metrics`, `/metrics/latest` |
| `internal/api/router.go` | Mount the routes |

**backend/agent (new module `github.com/clickmaster4285/nexus_infrastructure/backend/agent`)**

| File | Responsibility |
|---|---|
| `go.mod` | gopsutil/v4, gopkg.in/yaml.v3 |
| `cmd/nexus-agent/main.go` | Subcommands `enroll`, `run`, `install-service`, `version` |
| `internal/wire/wire.go` | JSON types shared by client and collector (copy of the `/agent/v1` contract) |
| `internal/config/config.go` | Paths, load/save config, key, state |
| `internal/collect/metrics.go` | `Collector` (delta-based CPU and network), filesystem/interface filters |
| `internal/collect/inventory.go` | `Inventory()` |
| `internal/buffer/buffer.go` | 10-minute FIFO of samples |
| `internal/client/client.go` | HTTP client, typed errors |
| `internal/runner/runner.go` | Collect/send loop, backoff, 401 handling, hourly inventory |
| `internal/service/service.go` | systemd unit + user + chown |

**frontend/src (create / modify)**

| File | Responsibility |
|---|---|
| `lib/agents-api.ts` | Types + calls for tokens, agent info, metrics |
| `hooks/useAgents.ts` | Token and agent React Query hooks |
| `hooks/useMetrics.ts` | Metrics hooks (15 s refresh) |
| `hooks/useNow.ts` | A clock that ticks every N ms |
| `utils/metricStats.ts` | Ranges, chart rows, formatters, `isAgentOffline` |
| `components/agents/install-agent-dialog.tsx` | Create token, show the commands once, list/revoke tokens |
| `components/resources/resource-monitoring.tsx` | Range picker, current cards, charts |
| `components/resources/agent-panel.tsx` | Agent info + revoke key |
| `components/resources/resources-table.tsx` | Export `AgentOfflineBadge`; show it in the status cell |
| `components/resources/resource-detail-dashboard.tsx` | Replace the Monitoring placeholder; Install Agent button for manual servers |
| `components/infrastructure/site-detail-dashboard.tsx` | Install Agent button |

---

### Task 1: TimescaleDB + `metric_points` + roll-ups (Step A)

**Files:**
- Create: `backend/core/migrations/20261203090000_timescale_metrics.sql`
- Create: `backend/core/migrations/20261203090100_metric_aggregates.sql`
- Test: `scratchpad/p3/zz_p3_timescale_test.go` → overlay as `backend/core/internal/api/zz_p3_timescale_test.go`

**Interfaces:**
- Produces:
  - table `metric_points(time timestamptz, resource_id uuid, name text, device text default '', value double precision)`, a hypertable with 1-day chunks;
  - caggs `metric_points_1m` and `metric_points_1h`, each with columns `bucket, resource_id, name, device, avg, min, max` and `materialized_only = false`.

- [ ] **Step 1: Write migration `20261203090000_timescale_metrics.sql`**

  Up, in this order:
  - `CREATE EXTENSION IF NOT EXISTS timescaledb;`
  - `CREATE TABLE metric_points` (columns above, all NOT NULL; no FK).
  - `SELECT create_hypertable('metric_points', by_range('time', INTERVAL '1 day'));`
  - `CREATE INDEX metric_points_series_idx ON metric_points (resource_id, name, device, time DESC);`
  - `SELECT add_retention_policy('metric_points', INTERVAL '7 days');`

  Down: `DROP TABLE IF EXISTS metric_points;`. Keep the extension; it is harmless.

  No compression for now (YAGNI: about 1M rows per host at 7 days).

- [ ] **Step 2: Write migration `20261203090100_metric_aggregates.sql`**

  The first line must be `-- +goose NO TRANSACTION`. Then, for `_1m` (bucket `1 minute`) and `_1h` (bucket `1 hour`), both built from `metric_points`:
  - `CREATE MATERIALIZED VIEW … WITH (timescaledb.continuous, timescaledb.materialized_only = false) AS SELECT time_bucket(INTERVAL '<b>', time) AS bucket, resource_id, name, device, avg(value) AS avg, min(value) AS min, max(value) AS max FROM metric_points GROUP BY bucket, resource_id, name, device WITH NO DATA;`
  - Refresh policies:
    - `_1m`: `add_continuous_aggregate_policy('metric_points_1m', start_offset => INTERVAL '1 hour', end_offset => INTERVAL '1 minute', schedule_interval => INTERVAL '1 minute')`
    - `_1h`: `start_offset '3 hours'`, `end_offset '1 hour'`, `schedule_interval '30 minutes'`
  - Retention: `add_retention_policy('metric_points_1m', INTERVAL '90 days')` and `('metric_points_1h', INTERVAL '365 days')`.

  Down: drop both views (`_1h` first).

- [ ] **Step 3: Confirm sqlc still parses the migrations**

  Run: `cd backend/core && sqlc generate && git status --short internal/db/sqlc`
  Expected: no error. The probe on 2026-12-02 confirmed sqlc accepts this DDL; caggs expose `bucket` as `interface{}`, so later queries cast `bucket::timestamptz`.

- [ ] **Step 4: Hand the user the goose command and stop until they say it ran**

  Command: `cd backend/core && goose -dir migrations postgres "$DATABASE_URL" up`

- [ ] **Step 5: Write scratch test `TestTimescaleReady`**

  The test checks these four things:
  - `SELECT extversion FROM pg_extension WHERE extname='timescaledb'` returns a row.
  - In a transaction that is rolled back: insert 3 rows for a random resource UUID, then `SELECT count(*) FROM metric_points WHERE resource_id=$1` = 3.
  - `SELECT count(*) FROM timescaledb_information.continuous_aggregates WHERE view_name IN ('metric_points_1m','metric_points_1h')` = 2.
  - `SELECT count(*) FROM timescaledb_information.jobs WHERE proc_name='policy_retention'` ≥ 3.

- [ ] **Step 6: Run it**

  Run: `cd backend/core && go test -overlay $SCRATCH/p3/overlay.json ./internal/api -run TestTimescaleReady -v`
  Expected: PASS.

- [ ] **Step 7: Hand over the commit message**

  `feat(backend): TimescaleDB metric_points hypertable with 1m/1h roll-ups and retention` (body: why narrow table, why NO TRANSACTION).

---

### Task 2: `enrollment_tokens`, `agents` and all Phase 3 queries (Step B)

**Files:**
- Create: `backend/core/migrations/20261203100000_create_agents.sql`
- Create: `backend/core/internal/db/queries/enrollment.sql`
- Create: `backend/core/internal/db/queries/agents.sql`
- Create: `backend/core/internal/db/queries/metrics.sql`
- Test: `scratchpad/p3/zz_p3_queries_test.go`

**Interfaces (generated sqlc names; later tasks use exactly these):**
- Consumes: `resources`, `sites`, `users`, `metric_points*` from earlier migrations.
- Produces (enrollment.sql):
  - `CreateEnrollmentToken :one` (params `SiteID, Label, TokenHash, ResourceID pgtype.UUID (narg), ExpiresAt, CreatedBy`). Written as `INSERT … SELECT … FROM sites WHERE id = site_id AND deleted_at IS NULL`, so it returns `pgx.ErrNoRows` for a missing or deleted site.
  - `ListEnrollmentTokensForSite :many` (newest first).
  - `GetEnrollmentTokenByHash :one`.
  - `RevokeEnrollmentToken :execrows` (only when `revoked_at IS NULL`).
  - `SpendEnrollmentToken :execrows`: `UPDATE … SET uses = uses + 1 WHERE id = $1 AND revoked_at IS NULL AND expires_at > now() AND (resource_id IS NULL OR uses = 0)`. This one statement is what makes attach tokens single-use.
- Produces (agents.sql):
  - `GetLiveResourceByExternalID :one`.
  - `CreateAgentResource :one`: kind `server`, source `agent`, status `pending`, `name = hostname`; INSERT…SELECT from the live site.
  - `ClaimResourceForAgent :one`: sets `external_id`, `source='agent'`, `hostname`, `ip`, `attributes = attributes || $attrs`, `last_seen_at = now()`, and `status = CASE WHEN sqlc.arg(reset_pending)::bool THEN 'pending' ELSE status END`, for a live id only.
  - `UpdateResourceInventory :exec`: `hostname`, `ip`, `attributes = attributes || $attrs`, `updated_at = now()`, live only.
  - `RevokeLiveAgentsForResource :exec`.
  - `CreateAgent :one`.
  - `GetLiveAgentByKeyHash :one`: joins `resources r ON r.id = a.resource_id AND r.deleted_at IS NULL`, with `a.revoked_at IS NULL`. It returns `AgentID, ResourceID, SiteID`.
  - `GetLiveAgentForResource :one`.
  - `TouchAgent :exec`: one CTE updating `agents.last_seen_at` and `resources.last_seen_at` to `now()`.
- Produces (metrics.sql):
  - `InsertMetricPoints :copyfrom` (`Time, ResourceID, Name, Device, Value`).
  - `MetricSeriesRaw`, `MetricSeries1m`, `MetricSeries1h :many`: params `ResourceID, Names []string, From, To, Step pgtype.Interval`. Each selects `time_bucket(sqlc.arg(step)::interval, <time|bucket>)::timestamptz AS t, name, device, avg(<value|avg>)::float8 AS value` with `name = ANY(sqlc.arg(names)::text[])`, grouped and ordered by name, device, t.
  - `LatestMetrics :many`: `DISTINCT ON (name, device)`, over the last 15 minutes.

- [ ] **Step 1: Write the migration**

  `enrollment_tokens`:
  - columns: `id UUID PK default gen_random_uuid()`, `site_id UUID NOT NULL REFERENCES sites(id) ON DELETE RESTRICT`, `label TEXT NOT NULL DEFAULT ''`, `token_hash TEXT NOT NULL UNIQUE`, `resource_id UUID NULL REFERENCES resources(id) ON DELETE CASCADE`, `expires_at TIMESTAMPTZ NOT NULL`, `revoked_at TIMESTAMPTZ NULL`, `uses INT NOT NULL DEFAULT 0`, `created_by UUID NULL REFERENCES users(id) ON DELETE SET NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`;
  - index `enrollment_tokens_site_idx(site_id)`.

  `agents`:
  - columns: `id`, `resource_id UUID NOT NULL REFERENCES resources(id) ON DELETE CASCADE`, `key_hash TEXT NOT NULL UNIQUE`, `machine_id TEXT NOT NULL`, `version TEXT NOT NULL DEFAULT ''`, `enrolled_via UUID NULL REFERENCES enrollment_tokens(id) ON DELETE SET NULL`, `last_seen_at`, `revoked_at`, `created_at`;
  - partial unique index `agents_resource_live_key ON agents(resource_id) WHERE revoked_at IS NULL`.

  Down drops both tables (`agents` first).

- [ ] **Step 2: Write the three query files as listed under Interfaces, then run `cd backend/core && sqlc generate && go build ./...`**

  Expected: builds. Check that `InsertMetricPointsParams` exists and that `Names` is `[]string`.

- [ ] **Step 3: Hand the user the goose command and stop until it ran**

- [ ] **Step 4: Write scratch test `TestSpendEnrollmentTokenSingleUse` and `TestLiveAgentExcludesDeletedResource`**

  Both run in one rolled-back transaction, using `sqlc.New(tx)`:
  - **Attach token** (`resource_id` set): the first `SpendEnrollmentToken` returns 1 and the second returns 0.
  - **Plain token:** two spends return 1 and 1.
  - **Expired token:** spending it returns 0.
  - **Deleted resource:** create a resource and an agent, then `UPDATE resources SET deleted_at = now()`. `GetLiveAgentByKeyHash` now returns `pgx.ErrNoRows`.

- [ ] **Step 5: Run the tests**

  Run: `go test -overlay … ./internal/api -run 'TestSpend|TestLiveAgent' -v`
  Expected: PASS.

- [ ] **Step 6: Hand over the commit message**

  `feat(backend): enrollment tokens, agents and metrics queries`.

---

### Task 3: `POST /agent/v1/enroll` (Step C, part 1)

**Files:**
- Create: `backend/core/internal/api/agent_auth.go` (only `newAgentKey` in this task)
- Create: `backend/core/internal/api/agent_enroll.go`
- Modify: `backend/core/internal/api/router.go` (mount `r.Post("/agent/v1/enroll", handleAgentEnroll(pool))` outside `requireAuth`)
- Create: `backend/core/internal/api/agent_ingest.go` (only the `agentInventory` type and `(agentInventory).fields()` in this task)
- Test: `scratchpad/p3/zz_p3_enroll_test.go`

**Interfaces:**
- Consumes: Task 2 queries; `hashToken`, `writeJSON`, `isUniqueViolation`.
- Produces:
  - `func newAgentKey() (raw, hash string, err error)`: same as `newSessionToken`; you may simply call it.
  - `type agentInventory struct { Hostname, OS, Kernel, CPUModel string; CPUCores int; MemoryBytes uint64; PrimaryIP string; IPs, MACs []string; Disks []agentDisk; Vendor, Model, AgentVersion string }`, with JSON tags in camelCase.
  - `type agentDisk struct { Mount string; TotalBytes uint64 }`.
  - `func (inv agentInventory) fields() (hostname string, ip *netip.Addr, attrs []byte)`: `attrs` holds only the agent-owned attribute keys from Global Constraints. An invalid `PrimaryIP` gives `nil`. Hostname is trimmed and capped at 253 characters.
  - Enroll request: `{"token","machineId","agentKey"?,"version","inventory":agentInventory}`.
  - Enroll response 200: `{"agentId","agentKey","resourceId","intervalSeconds":15}`.

- [ ] **Step 1: Write the failing scratch tests**

  Use `httptest` against `NewRouter(pool)` and a fresh `T3-` site, with cleanup that hard-deletes the agents, tokens, resources and site. Mint tokens by calling `CreateEnrollmentToken` directly with `hashToken(raw)`. Each test case below gives the input and the expected result:
  - `TestEnrollCreatesPendingServer`:
    - new machine-id → 200;
    - the resource has `kind=server`, `source=agent`, `status=pending`, `name == hostname == inventory.hostname`, and `external_id == "machine:"+id`;
    - `attributes.os` is set;
    - the token's `uses` is 1.
  - `TestEnrollRejectsBadToken`:
    - unknown token, expired token and revoked token → 401 each;
    - machineId `"xyz"` → 400 (must match `^[a-f0-9]{32}$`).
  - `TestEnrollReenrollWithOldKeyKeepsStatus`:
    - enroll, set the status to `online`, then re-enroll sending the returned `agentKey`;
    - expect the same `resourceId`, status still `online`, the old key no longer authenticating (`GetLiveAgentByKeyHash` → ErrNoRows), and a new key that does.
  - `TestEnrollReenrollWithoutKeySameSiteGoesPending`: same site, no old key → same resource, `status=pending`.
  - `TestEnrollOtherSiteConflict`: same machine-id with a token for a second site → 409, and the body contains the first site's code.
  - `TestEnrollAttachToManualServer`:
    - a manual server `name="db-01"`, `tags={"prod"}`, `status=online`, and an attach token for it;
    - enroll → `resourceId` is that server; `source=agent`, `name` still "db-01", tags kept, status still `online`, `hostname` from the inventory.
  - `TestEnrollAttachTokenSingleUse` (Review Focus 2): a second enroll with the same attach token and a different machine-id → 401.
  - `TestEnrollAttachConflicts`:
    - the attach target already has a live agent → 409;
    - the machine-id is already live on a different resource → 409.
  - `TestEnrollAfterResourceDeleted` (Review Focus 3): enroll, soft-delete that resource, re-enroll with the same machine-id → 200 with a **new** `resourceId` and `status=pending`.

- [ ] **Step 2: Run them to confirm they fail**

  Expected: FAIL (404 or a compile error, because the handler doesn't exist yet).

- [ ] **Step 3: Implement `handleAgentEnroll(pool *pgxpool.Pool) http.HandlerFunc`**

  - Body limit: `http.MaxBytesReader` at 1 MB.
  - The whole decision runs inside `pgx.BeginFunc(ctx, pool, …)` with `sqlc.New(tx)`, in this order:
    1. Load the token by hash. A missing, revoked or expired token → 401 `"invalid or expired enrollment token"`.
    2. `existing` = `GetLiveResourceByExternalID("machine:"+id)`.
    3. **Attach token:** if `existing` is set and is not the target → 409 `"this machine is already enrolled as <name>"`.
       - The target must be live, `kind=server`, at the token's site, and without a live agent (unless `existing` is the target) → otherwise 409.
       - Then `ClaimResourceForAgent(reset_pending=false)`.
    4. **Plain token with `existing`:**
       - **Proof:** `agentKey` is present and `GetLiveAgentByKeyHash(hash(agentKey)).ResourceID == existing.ID` → claim with `reset_pending=false`.
       - Otherwise, same site → claim with `reset_pending=true`.
       - Otherwise → 409 `"this machine is already enrolled at <site code>"` (load the site code with `GetSite`).
    5. Otherwise `CreateAgentResource`.
    6. `RevokeLiveAgentsForResource`, then `CreateAgent` with the new key hash, machine id, version and `enrolled_via`.
    7. `SpendEnrollmentToken`. 0 rows → 401 (a parallel enroll won), and the transaction rolls back.
  - Map the errors to these statuses: `pgx.ErrNoRows` from create (site deleted) → 401; unique violation → 409 `"this machine is already enrolled"`; anything else → 500, and log it.

- [ ] **Step 4: Run the Task 3 tests**

  Expected: all PASS.

- [ ] **Step 5: Smoke test with curl against `:5099`**

  Start the test server, mint a token through the Task 2 query in a one-off scratch test (the admin API arrives in Task 5), then:
  `curl -s -XPOST http://192.168.88.36:5099/agent/v1/enroll -d '{"token":"…","machineId":"<32hex>","version":"dev","inventory":{"hostname":"probe"}}'` → JSON containing `agentKey`.
  Clean up the probe resource by hard-deleting it in the scratch test.

- [ ] **Step 6: Hand over the commit message**

  `feat(backend): agent enrollment with per-agent keys and no silent takeover`.

---

### Task 4: `requireAgent`, metrics ingest, inventory ingest (Step C, part 2)

**Files:**
- Modify: `backend/core/internal/api/agent_auth.go`
- Modify: `backend/core/internal/api/agent_ingest.go`
- Modify: `backend/core/internal/api/router.go`. Add `r.Route("/agent/v1", …)` with a group using `requireAgent(pool)`, containing `Post("/metrics")` and `Put("/inventory")`. Keep `/enroll` outside that group.
- Test: `scratchpad/p3/zz_p3_ingest_test.go`

**Interfaces:**
- Consumes: Task 2 `GetLiveAgentByKeyHash`, `TouchAgent`, `InsertMetricPoints`, `UpdateResourceInventory`; Task 3 `agentInventory.fields()`.
- Produces:
  - `type agentIdentity struct { AgentID, ResourceID, SiteID pgtype.UUID }`.
  - `func agentFromContext(ctx) (agentIdentity, bool)`.
  - `func requireAgent(pool) func(http.Handler) http.Handler`:
    - Reads `Authorization: Bearer <key>`. A missing header, an unknown key, a revoked key or a deleted resource → 401 `"unauthorized"`.
    - Calls `TouchAgent` only when the last touch for this agent is ≥ 10 s ago. Track that in a package-level `sync.Map` of agentID → `time.Time`, stored before the call. A failed touch is logged, not returned.
  - Metrics request: `{"samples":[{"time":RFC3339,"values":[{"name","device","value"}]}]}`. Response 200: `{"accepted":n,"dropped":m}`.
  - Inventory request: an `agentInventory`. Response 204.

- [ ] **Step 1: Write the failing tests**

  Each test case below gives the input and the expected result:
  - `TestAgentAuth`:
    - no header → 401;
    - `Bearer junk` → 401;
    - a revoked agent → 401;
    - an agent whose resource is soft-deleted → 401;
    - a valid key on a **pending** resource → 200 (pending still ingests).
  - `TestMetricsIngest`:
    - two samples × three values → `accepted:6`;
    - `SELECT count(*) FROM metric_points WHERE resource_id` = 6;
    - `resources.last_seen_at` is set.
  - `TestMetricsRejectsMalformed`, each → 400 with nothing stored:
    - name `"CPU Usage"`;
    - a 65-character name;
    - a device longer than 128 characters;
    - a `NaN` value sent as the string `"NaN"`, which fails JSON decoding;
    - 5001 values in one request;
    - a body over 1 MB.
  - `TestMetricsDropsOutOfWindow` (Review Focus 1): one sample at now + 10 min and one at now − 8 days → 200 `{"accepted":0,"dropped":2}`.
  - `TestInventoryKeepsPersonFields` (Review Focus 4):
    - start from an agent resource with `name="renamed"`, `tags={"x"}`, `status=online`, `environment="prod"`, `attributes={"rack":"A1"}`;
    - PUT an inventory with `hostname="h2"`, `primaryIp="10.0.0.9"`, `os="Debian 13"`;
    - expect the person's fields unchanged, `hostname=h2`, `ip=10.0.0.9`, `attributes.os="Debian 13"`, and `attributes.rack` still `A1`.

- [ ] **Step 2: Run them to confirm they fail**

- [ ] **Step 3: Implement `requireAgent`, `handleAgentMetrics` and `handleAgentInventory`**

  - Metrics:
    - Validate the whole request first; any malformed name, device or value means 400 for the whole request.
    - Then split the points into in-window and dropped, and write the in-window ones with one `InsertMetricPoints` COPY.
    - `resource_id` always comes from `agentFromContext`, never from the body.
  - Inventory: `UpdateResourceInventory` with `fields()`.

- [ ] **Step 4: Run the Task 3 and Task 4 tests**

  Expected: PASS.

- [ ] **Step 5: Hand over the commit message**

  `feat(backend): agent metrics and inventory ingest behind per-agent keys`.

---

### Task 5: Admin API — enrollment tokens and agent info (Step D, part 1)

**Files:**
- Create: `backend/core/internal/api/enrollment_tokens.go`
- Modify: `backend/core/internal/api/router.go`. Inside the `requireAuth` group, add:
  - `sr.Post("/{id}/enrollment-tokens")` and `sr.Get("/{id}/enrollment-tokens")` under `/api/sites`;
  - `pr.Delete("/api/enrollment-tokens/{id}")`;
  - `rr.Get("/{id}/agent")` and `rr.Delete("/{id}/agent")` under `/api/resources`.
- Test: `scratchpad/p3/zz_p3_admin_test.go`

**Interfaces:**
- Consumes: Task 2 queries; `UserFromContext`; `siteIDFromURL`.
- Produces these JSON shapes (the frontend in Task 9 mirrors them exactly):
  - `publicEnrollmentToken`:
    - fields: `{id, siteId, label, resourceId: string|null, expiresAt, revokedAt: string|null, uses, createdAt, state}`;
    - `state` is one of `"active"|"expired"|"revoked"|"used"` (`used` = an attach token with `uses ≥ 1`).
  - Create, `POST /api/sites/{id}/enrollment-tokens`:
    - request body: `{label?: string, expiresInHours?: number, resourceId?: string}`;
    - response 201: `publicEnrollmentToken & {token: string}`;
    - `expiresInHours` defaults to 24 and must be 1–168 (otherwise 400);
    - `label` is trimmed and at most 80 characters;
    - with `resourceId`: the resource must be live, `kind=server` and at this site → otherwise 400 `"server not found at this site"`; it must not have a live agent → otherwise 409 `"this server already has an agent"`;
    - a deleted or missing site → 404.
  - `GET /api/sites/{id}/enrollment-tokens` → 200 `publicEnrollmentToken[]`, never `null`.
  - `DELETE /api/enrollment-tokens/{id}` → 204, or 404 when the token is missing or already revoked.
  - `publicAgent`, returned by `GET /api/resources/{id}/agent`:
    - fields: `{id, resourceId, machineId, version, enrolledAt, lastSeenAt: string|null}`;
    - 404 `"no agent"` when the resource has no live agent.
  - `DELETE /api/resources/{id}/agent` → 204 via `RevokeLiveAgentsForResource`, or 404 when there is no live agent.

- [ ] **Step 1: Write the failing tests**

  Call the router directly with a context user injected (`context.WithValue(ctx, userCtxKey, user)`, as the existing scratch tests do):
  - `TestCreateTokenDefaults`:
    - `{}` → 201;
    - `expiresAt` is about 24 h ahead (±1 min);
    - `token` is non-empty and its hash is stored, never the raw token;
    - `state` is `active`.
  - `TestCreateTokenValidation`:
    - `expiresInHours:0` → 400;
    - `expiresInHours:169` → 400;
    - a `resourceId` at another site → 400;
    - a server that already has an agent → 409;
    - an unknown site → 404.
  - `TestListAndRevokeTokens`:
    - the list holds the new token without a `token` field;
    - DELETE → 204;
    - the list now shows `state: "revoked"`;
    - DELETE again → 404.
  - `TestAgentInfoAndRevoke`:
    - after an enroll, GET returns `version` and `machineId`;
    - DELETE → 204, and that agent's key now gets 401 on `/agent/v1/metrics`;
    - GET → 404.

- [ ] **Step 2: Run them to confirm they fail**

- [ ] **Step 3: Implement the handlers**

  `created_by` comes from `UserFromContext`. `state` is computed in Go from `revoked_at`, `expires_at`, `resource_id` and `uses`.

- [ ] **Step 4: Run the Task 3–5 tests**

  Expected: PASS.

- [ ] **Step 5: Hand over the commit message**

  `feat(backend): admin endpoints for enrollment tokens and agent keys`.

---

### Task 6: Metrics query API (Step D, part 2)

**Files:**
- Create: `backend/core/internal/api/metrics_query.go`
- Modify: `backend/core/internal/api/router.go`. Under `/api/resources`, add `rr.Get("/{id}/metrics")` and `rr.Get("/{id}/metrics/latest")`.
- Test: `scratchpad/p3/zz_p3_query_test.go`

**Interfaces:**
- Consumes: Task 2 `MetricSeriesRaw/1m/1h`, `LatestMetrics`, `GetResource`.
- Produces:
  - `GET /api/resources/{id}/metrics?names=a,b&from=RFC3339&to=RFC3339&step=<seconds>`:
    - response 200: `{"source":"raw"|"1m"|"1h","stepSeconds":n,"series":[{"name","device","points":[[iso,value],…]}]}`, with `series` never `null`;
    - `names` is required, 1–20 names, each matching the metric-name regex;
    - `to` defaults to now and `from` to `to − 1h`;
    - `from ≥ to`, a range over 400 days, or an unparseable time → 400;
    - an unknown or deleted resource → 404.
  - `func pickMetricSource(rng, requestedStep time.Duration) (source string, step time.Duration)`:
    - source: `rng ≤ 6h` → raw, `≤ 7d` → `1m`, otherwise `1h`;
    - step = max(requested, the source's minimum (raw 15 s, 1m 60 s, 1h 3600 s), `rng/300` rounded up to a whole multiple of that minimum). At most about 300 points per series.
  - `GET /api/resources/{id}/metrics/latest` → `{"values":[{"name","device","value","time"}]}`, never `null`.

- [ ] **Step 1: Write the failing tests**

  - `TestPickMetricSource` (pure, table-driven):

    | Range | Requested step | Expected |
    |---|---|---|
    | 1 h | 0 | (raw, 15 s) |
    | 24 h | 0 | (1m, 300 s) |
    | 7 d | 0 | (1m, 2040 s) |
    | 30 d | 0 | (1h, 10800 s) |
    | 1 h | 600 s | (raw, 600 s) |

  - `TestMetricsQueryRaw`:
    - insert 8 points for `cpu.usage_pct` 15 s apart within the last 2 min;
    - query `names=cpu.usage_pct`;
    - expect `source:"raw"`, one series with device `""`, and between 1 and 8 points whose values are averages of what was inserted.
  - `TestMetricsQueryEmptyAndBadRange` (Review Focus 5):
    - a resource with no points → 200 `{"series":[]}`;
    - `from=to` → 400;
    - `from` 401 days ago → 400;
    - `from=garbage` → 400;
    - `names` missing → 400;
    - `names=Bad Name` → 400.
  - `TestLatestMetrics`: two points for the same series → only the newer value comes back.

- [ ] **Step 2: Run them to confirm they fail**

- [ ] **Step 3: Implement `pickMetricSource`, `handleResourceMetrics` and `handleLatestMetrics`**

  Group the query rows into series in Go, keeping the order of `names`.

- [ ] **Step 4: Run the Task 3–6 tests**

  Expected: PASS.

- [ ] **Step 5: Ask the user to restart :5000**

  Ask them to restart :5000 so the frontend tasks can use the real API. No migration is pending.

- [ ] **Step 6: Hand over the commit message**

  `feat(backend): metrics query API with raw / 1m / 1h source selection`.

---

### Task 7: Agent module — collection and buffer (Step E, part 1)

**Files:**
- Create: `backend/agent/go.mod`. Module `github.com/clickmaster4285/nexus_infrastructure/backend/agent`, go 1.27.4; `go get github.com/shirou/gopsutil/v4 gopkg.in/yaml.v3`.
- Create: `backend/agent/internal/wire/wire.go`
- Create: `backend/agent/internal/collect/metrics.go`
- Create: `backend/agent/internal/collect/inventory.go`
- Create: `backend/agent/internal/buffer/buffer.go`
- Test: `scratchpad/p3/agent/zz_p3_collect_test.go`, `zz_p3_buffer_test.go` (overlay under `backend/agent/internal/...`)

**Interfaces:**
- Produces:
  - `wire`:
    - `Value{Name, Device string; Value float64}`;
    - `Sample{Time time.Time; Values []Value}`;
    - `MetricsRequest{Samples []Sample}`;
    - `MetricsResponse{Accepted, Dropped int}`;
    - `Inventory`, which has the same fields and JSON tags as the core's `agentInventory`, plus `Disk`;
    - `EnrollRequest{Token, MachineID, AgentKey, Version string; Inventory Inventory}`;
    - `EnrollResponse{AgentID, AgentKey, ResourceID string; IntervalSeconds int}`.
  - `collect`:
    - `type Collector struct{…}`; `func NewCollector() *Collector`.
    - `func (c *Collector) Sample(ctx context.Context, now time.Time) wire.Sample`. The first call primes the CPU and network counters and leaves out `cpu.usage_pct`, `net.rx_bps` and `net.tx_bps`.
    - `func Inventory(ctx context.Context, version string) wire.Inventory`.
    - `func realFilesystem(fstype string) bool`: false for `tmpfs, devtmpfs, overlay, squashfs, proc, sysfs, cgroup, cgroup2, autofs, devpts, mqueue, nsfs, tracefs, fuse.lxcfs`.
    - `func physicalInterface(name string) bool`: false for `lo`, and for names starting with `veth`, `docker`, `br-`, `virbr`, `cni`, `flannel`, `cali`.
    - `func rateBps(prev, cur uint64, dt time.Duration) float64`: `(cur−prev)*8/dt.Seconds()`, and **0 when `cur < prev`** (counter reset) or `dt ≤ 0`.
  - `buffer`:
    - `type Queue struct{…}`; `func New(maxAge time.Duration) *Queue`.
    - `Push(s wire.Sample)`; `Batch(maxValues int) []wire.Sample` (oldest first, without removing).
    - `Commit(n int)`, which removes the first n samples.
    - `Prune(now time.Time) int`, which drops samples older than `maxAge` and returns how many it dropped.
    - `Len() int`.

- [ ] **Step 1: Write the failing tests**

  - `TestRealFilesystem`: `ext4`, `xfs`, `btrfs` → true; `tmpfs`, `overlay`, `squashfs` → false.
  - `TestPhysicalInterface`: `eth0`, `enp3s0`, `wlan0` → true; `lo`, `veth1a2b`, `docker0`, `br-123` → false.
  - `TestRateBps`: `(1000, 2000, 1s)` → 8000; `(2000, 1000, 1s)` → 0; `(0, 10, 0)` → 0.
  - `TestQueueBatchCommitPrune`:
    - push 3 samples with 2 values each;
    - `Batch(4)` returns the first 2 samples (never splits a sample, and always returns at least 1 sample even if it alone exceeds the limit);
    - `Commit(2)` then `Len()` = 1;
    - `Prune` with `maxAge` 10 min drops a sample 11 min old.
  - `TestCollectorSampleOnLinux`:
    - a real call on the dev box: the second `Sample` (after 1 s) contains `cpu.usage_pct` between 0 and 100;
    - `mem.used_pct`, `uptime.seconds` and at least one `disk.used_pct` with a non-empty device are present;
    - every name matches `^[a-z0-9._]{1,64}$`.

- [ ] **Step 2: Run them to confirm they fail**

  Run: `cd backend/agent && go test -overlay $SCRATCH/p3/agent/overlay.json ./internal/... -v`
  Expected: FAIL.

- [ ] **Step 3: Implement**

  - The metric names and units are exactly the spec's "Metrics the agent sends (v1)" table.
  - CPU % comes from `cpu.Times(false)` deltas: busy / total × 100.
  - Disks come from `disk.Partitions(false)` filtered by `realFilesystem`, de-duplicated by mount point.
  - Inventory:
    - `/etc/os-release` `PRETTY_NAME` for `os`;
    - `host.KernelVersion`, `cpu.Info()[0].ModelName`, `cpu.Counts(true)`, `mem.VirtualMemory().Total`;
    - interfaces filtered by `physicalInterface`;
    - `primaryIp` = the first IPv4 on a physical interface that is up and non-loopback;
    - `vendor` and `model` from `/sys/class/dmi/id/sys_vendor` and `product_name` when readable, otherwise empty.

- [ ] **Step 4: Run the tests**

  Expected: PASS.

- [ ] **Step 5: Hand over the commit message**

  `feat(agent): new nexus-agent module with host metric collection and send buffer`.

---

### Task 8: Agent client, commands, run loop, systemd (Step E, part 2)

**Files:**
- Create: `backend/agent/internal/config/config.go`
- Create: `backend/agent/internal/client/client.go`
- Create: `backend/agent/internal/runner/runner.go`
- Create: `backend/agent/internal/service/service.go`
- Create: `backend/agent/cmd/nexus-agent/main.go`
- Test: `scratchpad/p3/agent/zz_p3_client_test.go`, `zz_p3_runner_test.go`

**Interfaces:**
- Consumes: Task 7 `wire`, `collect`, `buffer`; the Task 3/4 API contract.
- Produces:
  - `config`:
    - constants `ConfigPath = "/etc/nexus-agent/config.yaml"`, `StateDir = "/var/lib/nexus-agent"`, `KeyFile = StateDir + "/agent.key"`, `StateFile = StateDir + "/state.json"`, `ServiceUser = "nexus-agent"`;
    - `type Config struct { URL string \`yaml:"url"\`; IntervalSeconds int \`yaml:"intervalSeconds"\`; InsecureHTTP bool \`yaml:"insecureHttp"\` }`;
    - `Load() (Config, error)`, `Save(Config) error`, `ReadKey() (string, error)`, `WriteKey(string) error` (mode 0600);
    - `WriteState(agentID, resourceID string) error`;
    - when env var `NEXUS_AGENT_ROOT` is set, it prefixes every path above (dev runs without root only).
  - `client`:
    - `type Client struct { BaseURL, Key string; HTTP *http.Client }` with a 10 s timeout;
    - `Enroll(ctx, wire.EnrollRequest) (wire.EnrollResponse, error)`;
    - `SendMetrics(ctx, []wire.Sample) (wire.MetricsResponse, error)`;
    - `PutInventory(ctx, wire.Inventory) error`;
    - sentinel errors: `ErrUnauthorized` (401), `ErrRejected` (other 4xx, wrapped with the body text). Network errors and 5xx come back as plain errors (retryable).
  - `runner`:
    - `func Run(ctx context.Context, cfg config.Config, c *client.Client, col *collect.Collector, version string) error`;
    - `func nextBackoff(cur time.Duration) time.Duration`: doubles from 1 s, capped at 60 s, with ±20 % jitter.
  - `service`: `func Install(binaryPath string) error`.
  - CLI:
    - `nexus-agent enroll --url URL --token T [--insecure-http]`
    - `nexus-agent run`
    - `nexus-agent install-service`
    - `nexus-agent version` (version set via `-ldflags "-X main.version=…"`, default `dev`)

- [ ] **Step 1: Write the failing tests**

  Use an `httptest.Server` fake API:
  - `TestClientErrors`: fake returns 401 → `errors.Is(err, ErrUnauthorized)`; 400 → `ErrRejected`; 503 → neither.
  - `TestNextBackoff`: starting at 1 s, it never exceeds 72 s (60 s + 20 %) and reaches the cap within 8 steps.
  - `TestRunnerResendsAfterOutage`:
    - interval 50 ms (test-only override);
    - the fake returns 503 for the first 5 calls and then 200;
    - after about 1 s, the samples the fake received are in time order with no gaps — every sample collected during the outage arrives.
  - `TestRunnerDropsRejectedBatch`: the fake answers 400 once → that batch is committed (discarded) and the next batch is sent. Not stuck.
  - `TestRunnerStopsOn401`: the fake answers 401 → no more metric POSTs for at least 3 intervals; the runner retries slowly (every 60 s) and does not exit.
  - `TestEnrollRefusesPlainHTTP`: the enroll command's URL check rejects `http://x` without `--insecure-http` and accepts it with the flag. Put that check in `func checkURL(raw string, insecure bool) error` in main.go so it can be tested.

- [ ] **Step 2: Run them to confirm they fail**

- [ ] **Step 3: Implement**

  - **Run loop.** On start, send the inventory, then again hourly or when its JSON hash changes. Then, every interval:
    - `Prune`, `Push(col.Sample)`;
    - `Batch(5000)` → `SendMetrics`;
    - on success, `Commit` and reset the backoff; if `Dropped > 0`, log `"API dropped N points outside its time window — check this host's clock"`;
    - `ErrRejected` → `Commit` and log;
    - `ErrUnauthorized` → log `"agent key rejected (revoked or server deleted) — re-enroll with a new token"` and back off at 60 s;
    - other errors → back off using `nextBackoff`.
  - **Enroll:**
    - read `/etc/machine-id` (trimmed);
    - send the existing key if `KeyFile` exists;
    - write the config, key and state;
    - if user `nexus-agent` exists, `chown -R` `StateDir` to it.
  - **install-service:**
    - must run as root;
    - `useradd --system --no-create-home --shell /usr/sbin/nologin nexus-agent` if missing;
    - copy the binary to `/usr/local/bin/nexus-agent`;
    - `chown -R nexus-agent:` `StateDir` and make `ConfigPath` readable to the group;
    - write `/etc/systemd/system/nexus-agent.service` (`User=nexus-agent`, `ExecStart=/usr/local/bin/nexus-agent run`, `Restart=always`, `RestartSec=5`, `NoNewPrivileges=true`, `ProtectSystem=strict`, `ReadWritePaths=/var/lib/nexus-agent`);
    - then `systemctl daemon-reload && systemctl enable --now nexus-agent`.

- [ ] **Step 4: Run the agent tests**

  Expected: PASS.

- [ ] **Step 5: Real run on the dev PC against `:5099`**

  1. Build: `CGO_ENABLED=0 go build -o $SCRATCH/p3/nexus-agent ./cmd/nexus-agent`.
  2. Enroll the dev box against `http://192.168.88.36:5099` with `--insecure-http`, using a token from the Task 5 API. Use `sudo`, or for this dev run only set `NEXUS_AGENT_ROOT=$SCRATCH/p3/root`.
  3. Run `nexus-agent run` for 1 minute.
  4. Check: `SELECT name, count(*) FROM metric_points WHERE resource_id = '<id>' GROUP BY name` lists the v1 names.
  5. Then hard-delete the test resource, its agent and its metric rows, since the DB is shared (spec, "Left to the builder").

- [ ] **Step 6: Hand over the commit message**

  `feat(agent): enroll, run loop with outage buffer, and systemd install`.

---

### Task 9: Frontend — API layer, hooks, Install Agent dialog (Step F, part 1)

**Files:**
- Create: `frontend/src/lib/agents-api.ts`
- Create: `frontend/src/hooks/useAgents.ts`
- Create: `frontend/src/components/agents/install-agent-dialog.tsx`
- Modify: `frontend/src/components/infrastructure/site-detail-dashboard.tsx` (an "Install Agent" outline button in the header actions)

**Interfaces:**
- Consumes: Task 5 JSON shapes (mirror the field names exactly); `api` from `@/lib/api`; `Dialog` from `components/ui/dialog`; `FormField`/`formInputClass` from `components/shared/form-field`; `useResources`.
- Produces:
  - `agents-api.ts`:
    - types `EnrollmentToken`, `CreatedEnrollmentToken = EnrollmentToken & { token: string }`, `AgentInfo`, `MetricSeries`, `MetricsResponse`, `LatestMetric`;
    - calls `listEnrollmentTokens(siteId)`, `createEnrollmentToken(siteId, { label?, expiresInHours?, resourceId? })`, `revokeEnrollmentToken(id)`, `getResourceAgent(resourceId)`, `revokeResourceAgent(resourceId)`, `getResourceMetrics(resourceId, { names: string[], from: string, to: string })`, `getLatestMetrics(resourceId)`.
  - `useAgents.ts`:
    - `agentKeys` with `tokens(siteId)` and `agent(resourceId)`;
    - `useEnrollmentTokens(siteId)`, `useCreateEnrollmentToken(siteId)`, `useRevokeEnrollmentToken(siteId)`, `useResourceAgent(resourceId, {enabled})`, `useRevokeResourceAgent(resourceId)`;
    - mutations invalidate the matching keys plus `["resources","list"]`;
    - `useResourceAgent` treats 404 as `null` (no agent) rather than an error.
  - `InstallAgentDialog({ open, onOpenChange, siteId, attachResourceId?: string })`.

- [ ] **Step 1: Write `agents-api.ts` and `useAgents.ts`**

  Run: `cd frontend && npm run typecheck` → passes.

- [ ] **Step 2: Build `InstallAgentDialog`**

  **Form:**
  - Label (optional).
  - Expires: a select of 1 h / 24 h (default) / 7 d.
  - "Attach to existing server": a select of `useResources({ siteId, kind: "server" })` filtered to `source === "manual"`, plus "No — create a new server" (default). It is preset and locked when `attachResourceId` is given.

  **After create:** replace the form with a one-time panel:
  - the token in a read-only mono input with a Copy button;
  - the warning "Shown once. Copy it now.";
  - three copyable command blocks, built from `process.env.NEXT_PUBLIC_API_URL` (fall back to the axios `api.defaults.baseURL`):

    ```
    scp nexus-agent <user>@<host>:~
    sudo ./nexus-agent enroll --url <API_URL> --token <TOKEN> --insecure-http
    sudo ./nexus-agent install-service
    ```

  Add `--insecure-http` only when the URL starts with `http://`.

  **Token list** (below the form, from `useEnrollmentTokens`):
  - shows label, state badge, expires, uses, and attach target name;
  - active tokens have a Revoke button with an inline confirm, like `site-form-dialog`.

- [ ] **Step 3: Wire the button**

  Add the Site Detail "Install Agent" button (lucide `Download` icon). It opens the dialog with `siteId`.

- [ ] **Step 4: Verify**

  - `npm run typecheck` passes.
  - In the browser at `http://192.168.88.36:3000`, on DC-2 → Install Agent:
    - create a token; the commands appear;
    - close and reopen: the list shows the token as active and does not show the secret;
    - revoke it: it shows as revoked.
  - Network tab: a single POST, and the raw token appears only in that response.

- [ ] **Step 5: Hand over the commit message**

  `feat(frontend): Install Agent dialog with one-time token and enroll commands`.

---

### Task 10: Frontend — monitoring charts, agent panel, offline badge (Step F, part 2)

**Files:**
- Create: `frontend/src/hooks/useNow.ts`, `frontend/src/hooks/useMetrics.ts`, `frontend/src/utils/metricStats.ts`
- Create: `frontend/src/components/resources/resource-monitoring.tsx`, `frontend/src/components/resources/agent-panel.tsx`
- Modify: `frontend/src/components/resources/resources-table.tsx` (status cell: badge + `AgentOfflineBadge`)
- Modify: `frontend/src/components/resources/resource-detail-dashboard.tsx`:
  - replace the "Monitoring" `Panel` (lines 170–181) with `<ResourceMonitoring>` spanning the full width, and move "Also at site" next to `AgentPanel`;
  - add the `AgentOfflineBadge` next to the header status;
  - add an "Install Agent" button when `resource.kind === "server" && resource.source === "manual"`, opening `InstallAgentDialog` with `attachResourceId`.

**Interfaces:**
- Consumes: Task 6 JSON; Task 9 `getResourceMetrics`, `getLatestMetrics`, `useResourceAgent`, `useRevokeResourceAgent`, `InstallAgentDialog`.
- Produces:
  - `useNow(intervalMs: number): number`: re-renders on that interval and starts from `Date.now()` in a `useState` initialiser.
  - `metricStats.ts`:
    - `METRIC_RANGES = { "1h": 3_600_000, "24h": 86_400_000, "7d": 604_800_000, "30d": 2_592_000_000 } as const`; `type MetricRange = keyof typeof METRIC_RANGES`;
    - `CHART_METRICS = ["cpu.usage_pct","mem.used_pct","net.rx_bps","net.tx_bps","disk.used_pct"]`;
    - `toChartRows(series: MetricSeries[], names: string[]): Array<{ t: number } & Record<string, number>>`: joins on timestamp, keyed `name` or `name|device`;
    - `formatBytes(n)`, `formatBps(n)`, `formatPct(n)`;
    - `isAgentOffline(resource: Resource, now: number): boolean`: true only when `source === "agent"` and (`lastSeenAt` is null or `now − lastSeenAt > 60_000`).
  - `useResourceMetrics(resourceId, range)`: query key includes the range; `refetchInterval` is 15 000 only when range is `"1h"`; `placeholderData` keeps the previous data while switching ranges.
  - `useLatestMetrics(resourceId)`: refetch every 15 000.
  - `AgentOfflineBadge({ resource, now })`: renders nothing when the agent isn't offline.
  - `ResourceMonitoring({ resource })` and `AgentPanel({ resource })`.

- [ ] **Step 1: Write `useNow`, `metricStats.ts` and `useMetrics.ts`**

  Run: `npm run typecheck` → passes.

- [ ] **Step 2: Build `ResourceMonitoring`**

  - Range tabs `1h · 24h · 7d · 30d` styled like the site-detail kind tabs.
  - Five current cards from `/metrics/latest`: CPU %, Memory %, the fullest disk % (max over devices, with the mount point as the sub-label), Net in, Net out (summed over interfaces).
  - Four Recharts `AreaChart`s styled like `server-details-dashboard.tsx` (tokens `var(--border)`, `var(--muted-foreground)`, `var(--popover)`): CPU %, Memory %, Network rx/tx (bps), Disk used % (one line per mount).
  - The X axis uses `t` (epoch ms), formatted as `HH:mm` for 1h/24h and `MMM d` for 7d/30d.
  - For non-agent resources, show the old placeholder text instead (no requests: `enabled: resource.source === "agent"`).
  - Empty state when `series` is empty: "Waiting for the first report from the agent…" (Review Focus 5).

- [ ] **Step 3: Build `AgentPanel`**

  - Shows version, machine id (mono, shortened), enrolled date, and last report via `lastSeenLabel`.
  - "Revoke key" opens an inline confirm, then `useRevokeResourceAgent`.
  - With no agent: "No agent installed." plus the Install Agent button when the server is manual.

- [ ] **Step 4: Add the offline badge**

  In `resources-table.tsx` and the detail header, use `useNow(15_000)` and `AgentOfflineBadge`. Manual resources never show it.

- [ ] **Step 5: Verify**

  - `npm run typecheck` passes.
  - With the dev-PC agent from Task 8 running against `:5000` (after the user restarted it), the resource detail page shows:
    - moving CPU chart on 1h;
    - switching to 24h, 7d and 30d does not error (7d/30d can be sparse);
    - the agent panel is filled in.
  - Stop the agent → within about 75 s the badge "Agent offline" shows on the detail page and on All Servers.
  - Manual seed servers show no badge and no metric requests in the Network tab.

- [ ] **Step 6: Hand over the commit message**

  `feat(frontend): live metric charts, agent panel and agent-offline badge`.

---

### Task 11: Spare Linux PC end to end, and docs (Step G)

**Files:**
- Modify: `docs/PHASE3.md` (status → "done"; add a "How to install the agent" section with the exact commands)
- Modify: `PLAN.md` (Next action → Step 3b, alert rules)
- Modify: `docs/BACKEND.md` (Phase 3a row; note the `backend/agent` module)

- [ ] **Step 1: Build the release binary**

  `cd backend/agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=0.1.0" -o nexus-agent ./cmd/nexus-agent`. Leave it in `backend/agent/` and tell the user to add `backend/agent/nexus-agent` to `.gitignore` (or add it yourself in the commit).

- [ ] **Step 2: Walk the user through the install on the spare PC**

  The user runs it: `scp`, `sudo ./nexus-agent enroll … --insecure-http`, `sudo ./nexus-agent install-service`. Confirm `systemctl status nexus-agent` shows it active and `journalctl -u nexus-agent -n 20` shows no errors.

- [ ] **Step 3: Walk through the spec's "Done when" list 1–8 together, recording each result in PHASE3.md**

  - For 4: stop :5000 for 2–3 minutes **only when the user does it**.
  - For 8: show `SELECT hypertable_name, config FROM timescaledb_information.jobs WHERE proc_name='policy_retention'`. The real deletion is only visible after 7 days, so that one is checked by the policy existing.

- [ ] **Step 4: Update the docs**

  Update the three docs files and hand over the commit message `docs: Phase 3a agent + metrics done, install guide`.

---

## Notes for whoever executes this

- Tasks 1 and 2 each stop for the user to run goose. Task 6 stops for an API restart.
- `GetResource` / `GetSite` already exist (Phase 2). Reuse them; don't add duplicates.
- If `go test -overlay` complains that a package has no non-test files (e.g. `backend/agent/internal/wire`), put the scratch test in the package that uses it.
