# Live connections · Step 1: No duplicate metric points (implementation plan)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A batch that the agent sends twice (because the API's reply was lost) is stored only once. A batch that arrives late (up to the 24 h the coming disk buffer can hold) still shows up in the 24h / 7d / 30d charts.

**Architecture:** A unique index on `metric_points (resource_id, name, device, time)` replaces today's identical non-unique index. Ingest switches from COPY (which can't skip conflicts) to one `INSERT … SELECT unnest(…) ON CONFLICT DO NOTHING` and reports `duplicates` next to `accepted`. The roll-up refresh windows widen to 26 h / 27 h, and the accepted point age shrinks from 7 d to 25 h to match. So every point that is accepted also reaches the roll-ups. The agent does not change.

**Tech Stack:** Go 1.27 · chi · sqlc 1.31 (pgx/v5) · goose · TimescaleDB 2.32.

**Spec:** [docs/superpowers/specs/2026-12-07-live-connections-design.md](../specs/2026-12-07-live-connections-design.md), section "Step 1: No duplicate points" (approved 2026-12-09). Read it alongside this plan.

## Global Constraints

- **The user runs goose.** Write the migration, then stop and give them: `cd backend/core && goose -dir migrations postgres "$DATABASE_URL" up`.
- **Rollout order (shared DB):** `:5000` and `:5099` use the same `nexus` database. Task 1's code ships and the **user restarts `:5000` first**. Only then does Task 2's migration run. Otherwise the old COPY insert on `:5000` fails on resends once the unique index exists.
- **Don't touch `:5000`.** The test server is `cd backend/core && PORT=:5099 go run ./cmd/server`. Stop it by PID (`ss -ltnp | grep 5099`), never with `pkill -f`.
- **No tests in the repo.** Scratch tests live in `/tmp/claude-1000/s/472827029050/scratchpad/ls1/` and run with `go test -overlay`. `overlay.json` maps `/home/dev-04/projects/NexusInfra/backend/core/internal/api/zz_ls1_ingest_test.go` to `…/scratchpad/ls1/zz_ls1_ingest_test.go`. DB tests load `godotenv.Load("../../../../.env")`, use a fresh random resource UUID (no FK on `metric_points`), and hard-delete its rows in `t.Cleanup`.
- **Don't delete files.** List them for the user to delete.
- **The user commits.** The task ends with a ready-to-paste commit message (with the why), not `git commit`.
- **Exact values:**
  - unique index `metric_points_series_key ON metric_points (resource_id, name, device, time DESC)`, replacing `metric_points_series_idx`
  - ingest point window **now − 25 h … now + 5 min** (was − 7 d)
  - `metric_points_1m` policy: start_offset **26 hours**, end_offset 1 minute, schedule 1 minute
  - `metric_points_1h` policy: start_offset **27 hours**, end_offset 1 hour, schedule 30 minutes
  - ≤ 5000 values per request (unchanged)
  - response `{"accepted": <new rows>, "duplicates": <skipped rows>, "dropped": <outside window>}`

**Why 25 h / 26 h / 27 h (planner's call, the spec left it to the builder):** the disk buffer (Step 2) keeps at most 24 h. Accepting points up to 7 d old was never needed, and the roll-up window can't safely reach 7 d: TimescaleDB warns that a refresh window touching data already removed by retention (raw = 7 d) deletes roll-up rows. 25 h = 24 h buffer + 1 h margin. The refresh windows add one bucket on top (1 min → 26 h, 1 h → 27 h). Cost: each policy run looks at a wider window, but a refresh only recomputes buckets the invalidation log marks as changed. With no late data that is just the last few minutes, so it stays cheap.

## Review Focus

1. **The same point twice inside one batch** (an agent bug or a merged resend) → stored once, no 500. `ON CONFLICT DO NOTHING` allows this, but `DO UPDATE` would not. Test: `TestIngestDuplicateInsideBatch` (Task 2).
2. **Two copies of the same batch at the same moment** (a retry while the first request is still running) → both 200, stored once. Test: `TestIngestConcurrentResend` (Task 2).
3. **The same instant written with another time-zone offset** (`…Z` vs `…+05:00`) → counted as duplicate, not stored twice. Test: `TestIngestSameInstantOtherZone` (Task 2).
4. **A full 5000-value batch** through `unnest` arrays → accepted in under 2 s. Test: `TestIngestLargeBatch` (Task 1).
5. **Duplicates already in the table when the migration runs** → `CREATE UNIQUE INDEX` fails and the whole migration rolls back. Checked before handing over goose: `TestNoExistingDuplicates` (Task 2).

---

### Task 1: Insert that skips duplicates and reports them

**Files:**
- Modify: `backend/core/internal/db/queries/metrics.sql:1-3` (replace `InsertMetricPoints :copyfrom`)
- Regenerate: `backend/core/internal/db/sqlc/metrics.sql.go`
- Stale after regenerate, **user deletes**: `backend/core/internal/db/sqlc/copyfrom.go` (sqlc doesn't remove it, and it won't compile without `InsertMetricPointsParams`)
- Modify: `backend/core/internal/api/agent_ingest.go` (`maxPointAge`, `handleAgentMetrics`)
- Test: `scratchpad/ls1/zz_ls1_ingest_test.go` + `scratchpad/ls1/overlay.json`

**Interfaces:**
- Produces (generated by sqlc; the probe on 2026-12-09 confirmed this exact output):
  - `func (q *Queries) InsertMetricPointsSkipDuplicates(ctx, arg InsertMetricPointsSkipDuplicatesParams) (int64, error)`, which returns the number of rows actually inserted
  - `type InsertMetricPointsSkipDuplicatesParams struct { Times []pgtype.Timestamptz; ResourceID pgtype.UUID; Names []string; Devices []string; Vals []float64 }`
- Test helper used again in Task 2: `func postMetrics(t *testing.T, pool *pgxpool.Pool, resourceID pgtype.UUID, body string) (status int, resp map[string]int)`. It calls `handleAgentMetrics(pool)` through `httptest`, with `context.WithValue(ctx, agentCtxKey{}, agentIdentity{ResourceID: resourceID})`.

- [ ] **Step 1: Replace the query in `metrics.sql`**

  sqlc 1.31 can't type multi-argument `unnest(a, b, c)` in `FROM`. Use one `unnest` per column in the select list; Postgres zips them row by row:

  ```sql
  -- name: InsertMetricPointsSkipDuplicates :execrows
  -- Skips rows that already exist (same resource, name, device and time), so
  -- an agent's resend after a lost reply never stores a point twice.
  INSERT INTO metric_points (time, resource_id, name, device, value)
  SELECT unnest(sqlc.arg('times')::timestamptz[]),
         sqlc.arg('resource_id')::uuid,
         unnest(sqlc.arg('names')::text[]),
         unnest(sqlc.arg('devices')::text[]),
         unnest(sqlc.arg('vals')::float8[])
  ON CONFLICT DO NOTHING;
  ```

- [ ] **Step 2: Regenerate, then ask the user to delete the stale file**

  Run: `cd backend/core && sqlc generate`
  Expected: no error. `metrics.sql.go` has the new method. `copyfrom.go` is still there, so ask the user to delete `backend/core/internal/db/sqlc/copyfrom.go` and wait.

- [ ] **Step 3: Write the scratch tests (they must pass before the migration too)**

  - `TestIngestReportsCounts`: 2 samples × 3 values at now − 1 min → 200, `{"accepted":6,"duplicates":0,"dropped":0}`; `count(*)` for the resource = 6.
  - `TestIngestTimeWindow`: one sample each at now − 26 h, now − 24 h and now + 6 min (1 value each) → `accepted 1, dropped 2`.
  - `TestIngestEmptyBatch`: `{"samples":[]}` → 200, `{"accepted":0,"duplicates":0,"dropped":0}`.
  - `TestIngestLargeBatch`: 200 samples × 25 values, 15 s apart, ending now − 1 min → `accepted 5000`, handler time < 2 s.

- [ ] **Step 4: Run them to see them fail**

  Run: `cd backend/core && go test -overlay /tmp/claude-1000/s/472827029050/scratchpad/ls1/overlay.json ./internal/api -run 'TestIngest(ReportsCounts|TimeWindow|EmptyBatch|LargeBatch)' -v`
  Expected: build failure (the handler still calls `InsertMetricPoints`) or FAIL on the missing `duplicates` key and the 26 h point being accepted.

- [ ] **Step 5: Change `handleAgentMetrics` and `maxPointAge`**

  - `maxPointAge = 25 * time.Hour`. Keep the comment honest: "the agent's disk buffer keeps at most 24 h".
  - Build the four slices instead of `[]InsertMetricPointsParams`, and call `InsertMetricPointsSkipDuplicates` once when there is at least one point.
  - Reply `{"accepted": inserted, "duplicates": len(points) − inserted, "dropped": dropped}`.
  - Update the handler's doc comment ("written with one COPY" → "inserted once; rows that already exist are skipped and counted as duplicates").
  - Validation and the 400s are unchanged. The agent's `wire.MetricsResponse` ignores the new key, so the agent needs no change.

- [ ] **Step 6: Run the tests, the build and a smoke start on :5099**

  Run the Step 4 command → PASS. Then run `go build ./... && go vet ./internal/api`. Then start `:5099` and run `curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:5099/agent/v1/metrics` → `401`. Stop `:5099` by PID.

- [ ] **Step 7: Hand over**

  Ask the user to **restart `:5000`** (rollout order). Check that the VM agent still reports: `ssh server@192.168.122.212 'journalctl -u nexus-agent --since "5 min ago" --no-pager | tail'` shows no errors, and the TESTING SERVER 1h chart keeps moving.

---

### Task 2: Unique index + wider roll-up windows (migration)

Starts only after the user confirms `:5000` was restarted with Task 1.

**Files:**
- Create: `backend/core/migrations/20261209090000_metric_points_unique.sql`
- Test: the same scratch file (new tests)

**Interfaces:**
- Consumes: `postMetrics` (Task 1).
- Produces: index `metric_points_series_key` (unique). Roll-up policies with start_offset 26 h (`_1m`) and 27 h (`_1h`).

- [ ] **Step 1: Prove there are no duplicates today**

  `TestNoExistingDuplicates` (read-only): `SELECT count(*) FROM (SELECT 1 FROM metric_points GROUP BY resource_id, name, device, time HAVING count(*) > 1) d` = 0. Run it. If it's not 0, stop and show the user the groups. Don't write a delete.

- [ ] **Step 2: Write the migration (transactional, no `NO TRANSACTION`)**

  Up, in this order:
  - `DROP INDEX IF EXISTS metric_points_series_idx;`
  - `CREATE UNIQUE INDEX metric_points_series_key ON metric_points (resource_id, name, device, time DESC);`, with a comment: same columns as the old index, so reads keep using it; a hypertable unique index must include `time`, and this one does.
  - `SELECT remove_continuous_aggregate_policy('metric_points_1m');`, then `add_continuous_aggregate_policy` with the 26 h values from Global Constraints. The same for `metric_points_1h` with 27 h. Add a comment with the "Why 25 h / 26 h / 27 h" reason in one or two lines.

  Down, the exact reverse: drop `metric_points_series_key`, recreate `metric_points_series_idx` (non-unique, same columns), and put back the policies at 1 hour / 3 hours.
  Then run `sqlc generate`. Expected: no error, and no change in `internal/db/sqlc` (the probe on 2026-12-09 confirmed that sqlc parses these statements).

- [ ] **Step 3: Hand the user the goose command, and stop until they say it ran**

  `cd backend/core && goose -dir migrations postgres "$DATABASE_URL" up`. It adds the unique index, removes the old one, and widens the two roll-up refresh windows.

- [ ] **Step 4: Write the scratch tests**

  - `TestUniqueSeriesIndex`: `pg_indexes` has `metric_points_series_key`, and its `indexdef` contains `UNIQUE` and `(resource_id, name, device, "time" DESC)`. `metric_points_series_idx` is gone.
  - `TestIngestSameBatchTwice`: post batch B (2 × 3 values) twice. The 2nd reply is `{"accepted":0,"duplicates":6,"dropped":0}`, and the row count stays 6.
  - `TestIngestDuplicateInsideBatch`: one body with the same sample twice (3 values) → `accepted 3, duplicates 3`, rows 3.
  - `TestIngestSameInstantOtherZone`: post B; resend B with every time written as the same instant at `+05:00` → `accepted 0, duplicates 6`.
  - `TestIngestConcurrentResend`: 2 goroutines post B at once → both 200, the sum of `accepted` = 6, rows 6.
  - `TestRollupPolicies`: joining `timescaledb_information.jobs` with `continuous_aggregates` on `materialization_hypertable_name = hypertable_name` gives `(config->>'start_offset')::interval` = `'26 hours'` for `metric_points_1m` and `'27 hours'` for `metric_points_1h`.
  - `TestLateBatchReachesRollup` (slow, ~2 min): post `test.late` = 42 at T = now − 5 h (whole minute + 10 s). Poll every 10 s for up to 150 s: `SELECT avg FROM metric_points_1m WHERE resource_id=$1 AND name='test.late' AND bucket = time_bucket('1 minute', $T)` → 42. (Before the migration it would never appear, because T is older than the old 1 h window.)

  Cleanup deletes the resource's raw rows. The next 1m refresh then removes its roll-up rows too, because they are inside the 26 h window.

- [ ] **Step 5: Run them**

  Run: `cd backend/core && go test -overlay /tmp/claude-1000/s/472827029050/scratchpad/ls1/overlay.json ./internal/api -run 'TestNoExistingDuplicates|TestUniqueSeriesIndex|TestIngest|TestRollupPolicies|TestLateBatchReachesRollup' -v -timeout 5m`
  Expected: all PASS, including Task 1's tests (they must still pass with the index in place).

---

### Task 3: Check on the real system and write it down

**Files:**
- Modify: `docs/PHASE3.md`: in the "How it works" map, one short paragraph on duplicate skipping and the roll-up windows. Point time window → **now − 25 h … now + 5 min**. Tick Step 1 in "Next".
- Modify: `PLAN.md`: tick "1 No duplicate metric points".

- [ ] **Step 1: The user checks `:5000` and the VM** (it's already running Task 1's code; the migration is now live)

  - TESTING SERVER detail page: the 1h / 24h / 7d charts look as before and keep moving.
  - VM: `journalctl -u nexus-agent --since "10 min ago" --no-pager` shows no errors.
  - pgAdmin: the `TestNoExistingDuplicates` query still returns 0 after ~15 min of live reports.

- [ ] **Step 2: Update PHASE3.md and PLAN.md** as listed under Files (the docs are LF; keep them so).

- [ ] **Step 3: Give the user the commit message**

  It covers Task 1 + Task 2 + the docs. Subject: `feat(backend): metric ingest skips duplicate points`. In 2–3 lines: the unique index plus `ON CONFLICT DO NOTHING` (resends after a lost reply no longer double points), the 25 h accept window with 26 h / 27 h roll-up refresh (late data from the disk buffer reaches every chart), and the `duplicates` count in the reply. End with the attribution trailer.
