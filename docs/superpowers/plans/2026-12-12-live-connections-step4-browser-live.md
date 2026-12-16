# Live connections · Step 4: Browser live stream for metrics (implementation plan)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The resource detail page updates from one live stream per browser tab instead of 15 s polling. While someone is actually looking at the 1h chart, the agent samples every 2 s for that page only. Those live samples are never stored. A CPU spike then shows on the chart in about 2–3 s.

**Architecture:**
- A new `.proto` service, `nexus.metrics.v1.MetricsService.WatchMetrics` (server-streaming), is served by Connect inside the chi router, behind `withCORS` and `requireAuth` (cookie), on the same port.
- An in-memory hub (`metric_hub.go`) fans out to the open watch streams: stored batches after ingest, and live samples from the agent. Publishing never blocks: a watcher whose buffer is full is dropped and reconnects.
- The hub counts live watchers per resource. On a change it pokes the agent's stream through the existing `agentHub`. The agent stream's loop then sends `SetLive{2, 60}` (renewed every 30 s) or `SetLive{0}`.
- The agent (0.3.0) runs a second sampler with its own collector while a `SetLive` is in force. It sends `LiveSample` messages (no seq, no ack, no buffer) and stops by itself when the TTL runs out or the stream drops.
- In the browser, one provider owns the single stream and writes arriving samples into the React Query cache of the 1h range and the latest values. It reloads by REST on every (re)connect, and falls back to 15 s polling while the stream is down.

**Tech Stack:**
- Go 1.27 · `connectrpc.com/connect` (already used) · buf. Owner installs `protoc-gen-es` via npm.
- Next 16 · React Query 5 · `@bufbuild/protobuf` v2 · `@connectrpc/connect` v2 · `@connectrpc/connect-web` v2 · TypeScript 7.

**Spec:** [docs/superpowers/specs/2026-12-07-live-connections-design.md](../specs/2026-12-07-live-connections-design.md), section "Step 4: Browser live stream for metrics", including "Live sampling: 2 s while watched, never stored" (approved 2026-12-09). Step 3 plan for the existing code: [2026-12-10-live-connections-step3-agent-grpc.md](2026-12-10-live-connections-step3-agent-grpc.md). How it works today: [docs/PHASE3.md](../../PHASE3.md) "How it works".

## Global Constraints

- **Spec values (verbatim):**
  - Live sampling every **2 s**, `SetLive{interval_seconds: 2, ttl_seconds: 60}`, renewed "about every **30 s**" while watchers remain; last watcher gone → `SetLive{0}`.
  - The agent stops by itself if no renewal arrives within `ttl_seconds` (60 s) **or the stream drops**.
  - Idle after **10 min** without mouse/keyboard input → "Live paused – click to resume".
  - Labels, exactly: `● Live · every 2 s` · `Updating every 15 s` · `Live paused – click to resume` · `Reconnecting…`
- **Never stored:** `LiveSample` goes only to the hub. It never reaches `ingestSamples`, `metric_points` or the agent's disk buffer.
- **One live connection per browser tab** (spec anti-goal). Plain http/1.1 allows 6 per server, and the stream holds one for as long as it is open.
- **Only `1h` asks for 2 s sampling.** On 24h/7d/30d, as on 1h while hidden or idle, the stream asks for `live: false`. The agent never samples at 2 s for those.
- **Watching** = detail page open **and** visible (Page Visibility API) **and** input in the last 10 min. A hidden tab or idle page closes the stream (Unwatch). Polling continues as today: React Query doesn't refetch in background tabs.
- **Auth:** the stream sits behind the same cookie login as REST (`requireAuth`). The session is rechecked every **60 s**. Logged out or expired → the stream ends with `Unauthenticated`.
- **Identity on the agent side is unchanged:** the key decides the resource, and `LiveSample` carries no ids.
- **Old agents keep working:** 0.2.x ignores `SetLive` (an unknown oneof case). The page then updates every 15 s from stored batches, and the label says `Updating every 15 s`.
- **Hooks keep their return shape** (CLAUDE.md "How a page works"). `useResourceMetrics` / `useLatestMetrics` gain an option, not a new return type.
- **Generated code is committed:** Go in `backend/proto/gen/`, TS in `frontend/src/gen/`. The owner runs `buf generate`, `npm install` and `go mod tidy`.
- **No migration** in this step.
- **Agent version `0.3.0`.** Upgrade = replace the binary and restart, as in Step 3.
- **Dev:** core on `:5099` (`HOST=127.0.0.1` for scratch, or the LAN IP for the browser), frontend on `:3001` with `NEXT_PUBLIC_API_URL=http://192.168.88.36:5099`. Add `http://192.168.88.36:3001` to `CORS_ORIGINS` for that run only. Never touch `:5000`; ask the owner to restart it.
- **No tests in the repo:** scratch tests in `<scratchpad>/ls4/`, overlaid as `<pkg>/zz_ls4_<topic>_test.go` with `go test -overlay`. DB tests use a `T4-ls4-…` site and clean up in `t.Cleanup`. The frontend has no test runner: `npm run typecheck` plus the browser checks in Task 6.
- **Owner rules:** split each task into small pieces, stop after each piece, explain each changed file (before → now → why), and give a commit message. Don't delete files; list them for the owner.

## Review Focus

1. **A stalled browser (or a laptop going to sleep mid-stream) must never slow ingest or the agent stream.** Publishing is non-blocking; a full watcher is dropped and its stream ends. Test: `TestHubSlowWatcherDropped` (Task 2).
2. **A tab closes or the network drops without a goodbye** → the watcher count falls, `SetLive{0}` goes to the agent, and in any case the agent stops within 60 s by TTL. Tests: `TestLiveStopsWhenLastWatcherLeaves` (Task 3), `TestLiveTTLStops` (Task 4).
3. **The agent reconnects while someone is watching** → the new stream gets `SetLive` right after Hello, and live resumes without the browser doing anything. Test: `TestLiveResentOnNewAgentStream` (Task 3).
4. **Logged out in another tab while the stream is open** → the stream ends within 60 s, and no data keeps flowing to a logged-out browser. Test: `TestWatchSessionRevoked` (Task 2).
5. **Two watchers on the same resource, one leaves** → live continues for the other; only the last one stops it. One live watcher plus one `live:false` watcher → live stays on. Test: `TestLiveCountsWatchers` (Task 3).

---

### Task 1: The contract and generated code

**Files:**
- Modify: `backend/proto/nexus/agent/v1/agent.proto`
- Create: `backend/proto/nexus/metrics/v1/metrics.proto`
- Create: `backend/proto/buf.gen.ts.yaml` (TS only, metrics package only)
- Generate (owner): `backend/proto/gen/nexus/agent/v1/*`, `backend/proto/gen/nexus/metrics/v1/{metrics.pb.go, metricsv1connect/metrics.connect.go}`, `frontend/src/gen/nexus/metrics/v1/metrics_pb.ts`
- Modify: `frontend/package.json` (owner runs `npm install`)
- Modify: `docs/BACKEND.md`: tools table (`protoc-gen-es`, npm deps), and a note that `frontend/src/gen/` is generated

**Interfaces (produces):**

```proto
// agent.proto: new messages, new oneof cases (field numbers are final)
message SetLive { uint32 interval_seconds = 1; uint32 ttl_seconds = 2; }  // interval 0 = stop
message LiveSample { repeated Sample samples = 1; }                     // no seq, never acked
// AgentMessage.msg  += LiveSample live_sample = 4;
// ServerMessage.msg += SetLive set_live = 2;

// metrics.proto
syntax = "proto3";
package nexus.metrics.v1;
option go_package = "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/metrics/v1;metricsv1";
service MetricsService {
  rpc WatchMetrics(WatchMetricsRequest) returns (stream WatchMetricsResponse);
}
message WatchMetricsRequest { string resource_id = 1; bool live = 2; }  // live: ask for 2 s sampling
message MetricValue { string name = 1; string device = 2; double value = 3; }
message MetricSample { int64 time_ms = 1; repeated MetricValue values = 2; }
message WatchMetricsResponse {
  repeated MetricSample samples = 1;  // empty = heartbeat
  bool live = 2;                      // true: 2 s live sample (never stored); false: stored 15 s batch
}
```

- `buf.gen.ts.yaml`: `version: v2`, one plugin `local: ../../frontend/node_modules/.bin/protoc-gen-es`, `out: ../../frontend/src/gen`, `opt: target=ts`. The owner runs it with `--path nexus/metrics`.
- npm: `@bufbuild/protobuf@^2`, `@connectrpc/connect@^2`, `@connectrpc/connect-web@^2` (dependencies); `@bufbuild/protoc-gen-es@^2` (devDependency).

- [ ] **Step 1:** Edit both `.proto` files as above. Run `cd backend/proto && buf lint` → clean. If STANDARD wants `WatchMetricsResponse` to end in `Response`, it already does.
- [ ] **Step 2 (owner):**
  - `cd frontend && npm install @bufbuild/protobuf@^2 @connectrpc/connect@^2 @connectrpc/connect-web@^2 && npm install -D @bufbuild/protoc-gen-es@^2`
  - `cd backend/proto && buf generate && buf generate --template buf.gen.ts.yaml --path nexus/metrics`
  - `cd backend/core && go mod tidy`
- [ ] **Step 3:**
  - `cd backend/core && go build ./... && go vet ./...` and the same in `backend/agent` → clean. Nothing uses the new types yet; old agents still build.
  - `cd frontend && npm run typecheck` → clean.
- [ ] **Step 4:** Commit message: `feat(proto): metrics watch service and live sampling messages`.

---

### Task 2: Core: watch stream, hub and stored-batch fan-out

**Files:**
- Create: `backend/core/internal/api/metric_hub.go`
- Create: `backend/core/internal/api/metrics_watch.go`
- Modify: `backend/core/internal/api/router.go`: mount the handler in the `requireAuth` group
- Modify: `backend/core/internal/api/cors.go`: allow the Connect request headers
- Modify: `backend/core/internal/api/agent_grpc.go`: publish after a stored batch

**Interfaces:**
- Produces (`metric_hub.go`):

```go
type watchEvent struct { samples []*metricsv1.MetricSample; live bool }

type metricHub struct { /* mu; watchers map[string]map[*watcher]struct{} */ }
var metricWatchers = newMetricHub()

// subscribe registers a watcher for resourceID. events gets every published
// event (buffer watchBuffer); dropped is closed if the watcher fell behind
// (its events are then discarded). cancel is safe to call twice.
func (h *metricHub) subscribe(resourceID string, live bool) (events <-chan watchEvent, dropped <-chan struct{}, cancel func())
func (h *metricHub) publish(resourceID string, ev watchEvent) // never blocks
func (h *metricHub) liveWanted(resourceID string) bool          // ≥1 live watcher (Task 3 uses it)
```

  - `const watchBuffer = 64`.
  - `var watchHeartbeatEvery = 20 * time.Second` and `var watchSessionRecheckEvery = 60 * time.Second`, as vars so tests can shorten them.
- Produces (`metrics_watch.go`):
  - `func newMetricsWatchHandler(pool *pgxpool.Pool) (string, http.Handler)` returns `metricsv1connect.NewMetricsServiceHandler(...)`.
  - `WatchMetrics`:
    1. Parse `resource_id` (`pgtype.UUID.Scan`); a bad id → `InvalidArgument`.
    2. `GetResource`: not found / deleted → `NotFound`.
    3. Subscribe, then send one heartbeat at once, so the browser knows the stream is up.
    4. Loop on: events → `Send`; `dropped` → return `ResourceExhausted` "watcher fell behind"; heartbeat tick → `Send(&WatchMetricsResponse{})`; recheck tick → if `loadUserFromRequest` on a request rebuilt from the stream's headers fails → return `Unauthenticated`; `ctx.Done()` → return nil.
  - Factor the cookie lookup into `sessionUserFromHeader(ctx, q, h http.Header) (sqlc.User, error)`. Both `loadUserFromRequest` and the recheck call it.
- Produces (`agent_grpc.go`): after `storeBatch` succeeds and the ack is sent, `metricWatchers.publish(rid, watchEvent{samples: toWatchSamples(b.GetSamples()), live: false})`. Rejected batches are not published.
  - Add `func toWatchSamples([]*agentv1.Sample) []*metricsv1.MetricSample` in `metric_hub.go`; Task 3 uses it too.
- Router: inside the `requireAuth` group, `pr.Handle(watchPath+"*", watchHandler)`, so chi's CORS, Logger and Recoverer apply and the cookie is checked before the stream opens.
- CORS: `Access-Control-Allow-Headers: Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms`.

- [x] **Step 1: Write the failing tests** (`zz_ls4_watch_test.go`, package `api`, httptest server with HTTP/1.1 like a browser, real DB, a `T4-ls4-…` site, a resource, an agent, and a user + session made through the existing sqlc queries. Client: `metricsv1connect.NewMetricsServiceClient(http.DefaultClient, url)`, Connect protocol, `Cookie: nexus_session=<raw>`):
  - `TestWatchNeedsLogin`: no cookie → the stream fails with `Unauthenticated`, or HTTP 401 surfaced as `Unauthenticated`/`Unknown`; assert it is not OK and no message arrives.
  - `TestWatchFirstMessageIsHeartbeat`: logged in → the first message has 0 samples within 1 s.
  - `TestWatchGetsStoredBatch`: open a watch, then send a batch over an agent stream (reuse the Step 3 test helpers) → the watcher gets `live=false` with the same `time_ms` and values. A rejected batch (invalid metric name) is not delivered.
  - `TestWatchUnknownResource`: a random UUID → `NotFound`; `"abc"` → `InvalidArgument`.
  - `TestWatchSessionRevoked`: `watchSessionRecheckEvery = 200ms`; delete the session row → the stream ends with `Unauthenticated` within 1 s.
  - `TestHubSlowWatcherDropped` (unit, no DB): subscribe, publish `watchBuffer+1` events without reading → `dropped` is closed, and `publish` returned each time in under 1 ms. A second, reading watcher got all of them.
  - `TestHubCancelTwice`: `cancel(); cancel()` → no panic, and `liveWanted` is false.
- [x] **Step 2:** Run with `go test -race -overlay <scratchpad>/ls4/overlay.json ./internal/api -run 'TestWatch|TestHub'` → FAIL (undefined: `metricWatchers` / no route).
- [x] **Step 3:** Implement the files above.
- [x] **Step 4:**
  - Tests PASS with `-race`, and the Step 3 scratch tests `TestLS3GRPCStillWorks` / `TestLS3HelloUpdatesVersion` still pass (rewrite them if the scratchpad was cleared).
  - `go vet` clean. 0 `T4-ls4` rows left.
- [x] **Step 5:** Commit message: `feat(core): browser watch stream for a resource's metrics`. _(done 2026-12-14)_

---

### Task 3: Core: live control (`SetLive`) and `LiveSample` fan-out

**Files:**
- Modify: `backend/core/internal/api/metric_hub.go`: watcher count transitions call the agent hub
- Modify: `backend/core/internal/api/agent_hub.go`: each stream gets a live-change signal
- Modify: `backend/core/internal/api/agent_grpc.go`: send `SetLive`; handle `LiveSample`

**Interfaces:**
- Consumes: `metricWatchers.liveWanted`, `toWatchSamples` (Task 2).
- Changes (`agent_hub.go`):
  - `register(resourceID string) (closed <-chan struct{}, liveChanged <-chan struct{}, unregister func())`. `liveChanged` has capacity 1 and coalesces signals.
  - New `func (h *agentHub) pokeLive(resourceID string)`: a non-blocking send to every stream of that resource.
- `metricHub`: when a resource's live-watcher count goes 0→1 or 1→0 (subscribe, cancel or drop), it calls `agentStreams.pokeLive(rid)` after releasing its own lock.
- `agent_grpc.go` Connect loop:
  - Constants: `liveIntervalSeconds = 2`, `liveTTLSeconds = 60`, and `var liveRenewEvery = 30 * time.Second`.
  - Track `liveOn bool`. `sendLive()` does:
    - `liveWanted` → `Send(SetLive{2, 60})` and set `liveOn = true`;
    - else, if `liveOn` → `Send(SetLive{0, 0})` and set `liveOn = false`.
  - When `sendLive()` runs:
    - After Hello. Also right after register, so an agent that sends no Hello still gets it.
    - On every `liveChanged`.
    - On every `liveRenewEvery` tick, but only while `liveOn`.
  - A `Send` error ends the stream, the same as an ack send error.
  - `AgentMessage_LiveSample` → `validateSamples` on the converted samples. Invalid → log at most once a minute per stream and drop it. Valid → `metricWatchers.publish(rid, watchEvent{toWatchSamples(...), live: true})`. **No** `ingestSamples`, no ack.
  - Log lines: `agent stream: <agent> live on (every 2s)` and `… live off`, logged on change only.

- [x] **Step 1: Write the failing tests** (`zz_ls4_live_test.go`; an agent stream as in the Step 3 tests, plus watch streams from Task 2):
  - `TestLiveStartsWithFirstWatcher`: agent connected, no watcher → no `SetLive` within 300 ms. Open a `live:true` watch → the agent receives `SetLive{2, 60}` within 1 s.
  - `TestLiveStopsWhenLastWatcherLeaves`: cancel the watch's context, with no goodbye → the agent receives `SetLive{0}` within 1 s.
  - `TestLiveCountsWatchers`:
    - Two `live:true` watches; cancel one → no `SetLive{0}` within 300 ms; cancel the other → `SetLive{0}`.
    - A `live:false` watch alone never triggers `SetLive{2,…}`.
  - `TestLiveRenewed`: `liveRenewEvery = 200ms` → at least 3 `SetLive{2, 60}` within 1 s while watched.
  - `TestLiveResentOnNewAgentStream`: watch first; then the agent connects and sends Hello → it receives `SetLive{2, 60}` within 1 s.
  - `TestLiveSampleFanOutNotStored`:
    - The agent sends `LiveSample` (2 samples) → the watcher gets `live=true` with the same values.
    - `SELECT count(*) FROM metric_points WHERE resource_id=$1` is unchanged, and no `Ack` arrives at the agent within 300 ms.
    - An invalid `LiveSample` (bad name) → nothing is published, and the stream stays open (a following valid batch is still acked).
- [x] **Step 2:** Run → FAIL.
- [x] **Step 3:** Implement.
- [x] **Step 4:** All `TestWatch|TestHub|TestLive` and the Step 3 tests PASS with `-race`; 0 rows left.
- [x] **Step 5:** Commit message: `feat(core): ask the agent for 2 s live samples while someone watches`. _(done 2026-12-14)_

---

### Task 4: Agent 0.3.0: live sampler

**Files:**
- Modify: `backend/agent/internal/runner/runner.go` (or create `runner/live.go` for the live parts, if runner.go would pass ~650 lines)
- Modify: `backend/agent/internal/wire/proto.go`: `LiveToProto(samples []Sample) *agentv1.AgentMessage` (values through `toUTF8`)

**Interfaces:**
- Consumes: `agentv1.SetLive`, `agentv1.LiveSample` (Task 1). Existing: `client.Stream`, `sampler` interface, `collect.NewCollector`.
- New on `agent`:
  - `liveCol sampler`: its own collector, so the stored 15 s points never shift.
  - `liveCtl chan *agentv1.SetLive` (cap 1, newest wins).
  - `liveOut chan wire.Sample` (cap 4; when full, the newest sample is dropped).
  - `newAgent` takes a `liveCol sampler` argument; `Run` passes `collect.NewCollector()`.
- `func (a *agent) liveSampler(ctx context.Context)` runs as a third goroutine in `run`, and `wg` waits for it.
  - On `SetLive{n>0, ttl}`: if off → log `live sampling on (every 2s)`, take one priming sample and throw it away (the first sample has no CPU/net rate), then sample every `n` s. The deadline is now + `ttl`; each renewal moves it.
  - On `SetLive{0}`, on the deadline passing, or on `liveStop` → log `live sampling off` and stop the ticker.
  - Never touches the buffer.
- Session changes:
  - The receive goroutine routes `SetLive` straight to `liveCtl`, without blocking, instead of putting it on `msgs`. That way `waitAck` never swallows it.
  - The idle select and `waitAck` also take from `liveOut` and send `LiveToProto(...)`. A send error is treated like any send error.
  - When the session ends for any reason, `liveCtl <- SetLive{0}` (non-blocking, replacing any pending value). This is the "stream drops → stops" rule.
- Vars for tests: `liveTTLOverride time.Duration`. The 2 s interval comes from the message, so tests can send `interval_seconds: 1`.

- [x] **Step 1: Write the failing tests** (`zz_ls4_runner_live_test.go` in `.remember/ls4/`, overlay into `runner`; fake core sends `SetLive`):
  - `TestLiveOnSendsLiveSamples`: the fake core sends `SetLive{1, 60}` → ≥ 2 `LiveSample` within 2.5 s. The disk buffer's pending count doesn't grow from live samples, and no `Batch` carries more samples than the 15 s sampler produced.
  - `TestLiveOffStops`: `SetLive{0}` → no `LiveSample` after 1.2 s.
  - `TestLiveTTLStops`: `SetLive{1, 2}` and no renewal → samples stop within 3.2 s; journal line `live sampling off`.
  - `TestLiveStopsWhenStreamDrops`: the fake core closes the stream → no `LiveSample` on the next stream until a new `SetLive`.
  - `TestLiveDoesNotShiftStored`: with live on, the stored sampler's `cpu.usage_pct` comes from its own collector (fake samplers record their calls: the stored sampler is called only on its 15 s ticks).
  - `TestSetLiveDuringAckWait`: the core holds the ack for 1 s and sends `SetLive` meanwhile → live starts, and the ack is still matched.
- [x] **Step 2:** Run → FAIL (before implement).
- [x] **Step 3:** Implement (`wire.LiveToProto`, `runner/live.go`, session / `waitAck` wiring).
- [x] **Step 4:** All PASS with `-race`, 3 runs in a row (2026-12-14). Build 0.3.0 → `version` prints `0.3.0` (binary under `.remember/ls4/nexus-agent`).
- [x] **Step 5:** Commit message: `feat(agent): 2 s live sampling on request, never buffered (0.3.0)`. _(ready — commit when asked)_

---

### Task 5: Frontend: one stream per tab, cache merge, label

**Files:**
- Create: `frontend/src/lib/metrics-stream.ts`: Connect transport + client
- Create: `frontend/src/components/providers/live-metrics-provider.tsx`: the single stream, plus the `useLiveMetrics` hook it exports
- Create: `frontend/src/hooks/usePageActivity.ts`: visibility + 10 min idle
- Modify: `frontend/src/components/providers/app-providers.tsx`: wrap children in `LiveMetricsProvider` (inside `QueryClientProvider`)
- Modify: `frontend/src/hooks/useMetrics.ts`: `options.streaming?: boolean` → `refetchInterval: false` while streaming
- Modify: `frontend/src/utils/metricStats.ts`: pure merge helpers
- Modify: `frontend/src/components/resources/resource-monitoring.tsx`: use the hook, show the label

**Interfaces:**
- `metrics-stream.ts`: `export const metricsClient = createClient(MetricsService, createConnectTransport({ baseUrl: process.env.NEXT_PUBLIC_API_URL!, fetch: (i, init) => fetch(i, { ...init, credentials: "include" }) }))`.
- `metricStats.ts` (pure, no React):
  - `export function mergeLiveIntoRange(data: MetricsResponse, samples: LiveSampleIn[], now: number, windowMs: number): MetricsResponse`:
    - Appends points to the matching series (by name and device), creating a series if missing.
    - Replaces a point with the same timestamp.
    - Drops points older than `now - windowMs`, and keeps points sorted.
  - `export function mergeLiveIntoLatest(latest: LatestMetric[], samples: LiveSampleIn[]): LatestMetric[]`: newest time wins per name and device.
  - `type LiveSampleIn = { timeMs: number; values: { name: string; device: string; value: number }[] }`.
- `live-metrics-provider.tsx`:
  - `export type LiveStatus = "live" | "updating" | "paused" | "reconnecting" | "off"`
  - `export function useLiveMetrics(resourceId: string, opts: { enabled: boolean; live: boolean }): { status: LiveStatus; resume: () => void }`
  - Exactly **one** active subscription. When a second caller asks, the newest replaces the older one.
  - Behaviour:
    - Before each (re)connect, `invalidateQueries` on `metricKeys.range(id, "1h")` and `metricKeys.latest(id)`. This is the REST reload, so nothing is missed.
    - Each message → `setQueryData` with the two merge helpers. Live samples are merged only into the `1h` range cache; stored samples go to both.
    - Backoff on error: 1 s doubling to 30 s.
    - No message for 45 s → abort and reconnect.
    - `ResourceExhausted` → reconnect at once.
    - `Unauthenticated` → stop (`off`); the REST calls then hit 401 as usual.
  - `status`:
    - `paused` when `usePageActivity` reports idle;
    - `reconnecting` while not connected;
    - `live` if a `live=true` message arrived in the last 6 s;
    - otherwise `updating`.
- `usePageActivity(idleMs = 600_000): { visible: boolean; idle: boolean; resume: () => void }`.
  - Listens for `visibilitychange`, `pointermove`, `keydown` and `pointerdown`, throttled to 1 per second.
  - `resume()` clears the idle state.
- In `resource-monitoring.tsx`:
  - `enabled = isAgent && visible && !idle`, and `live = range === "1h"`.
  - Pass `streaming: status === "live" || status === "updating"` to both metric hooks.
  - The label goes left of the range tabs: the exact spec strings. `paused` is a button that calls `resume`; `off` shows nothing.

- [x] **Step 1:** Write the merge helpers, then `npm run typecheck` → clean. _(2026-12-15)_
- [x] **Step 2:** Write the provider, `usePageActivity`, the `useMetrics` option and the wiring, then `npm run typecheck` → clean, and `npm run build` → clean. _(2026-12-15)_
- [ ] **Step 3:** Dev check against `:5099`. Follow Task 6 Step 1 for the setup.
  - DevTools Network: exactly one `WatchMetrics` request per tab, and it stays pending.
  - No `/metrics?` or `/metrics/latest` polls every 15 s while the label says `Updating…` or `● Live…`.
  - Switching 1h → 24h makes a new request with `live:false`.
- [x] **Step 4:** Commit message: `feat(frontend): live metrics stream on the resource page (one per tab)`. _(ready — commit when asked)_

---

### Task 6: Dev run, owner restart, VM upgrade, "Done when" checks

**Files:** none (checks only). Results go into Task 7's docs.

- [x] **Step 1: Dev run on `:5099`.** Smoke passed 2026-12-15 (throwaway T4-ls4 agent + `:3001`); cleaned up afterward.
- [x] **Step 2: Owner restarts `:5000` and runs the frontend as usual; owner upgrades the VM to 0.3.0** (2026-12-15).
- [x] **Step 3: Owner runs the spec's "Done when" checks on the VM.** All 8 pass 2026-12-15 (DB: 15 s cadence while watching, 0 duplicates, 0 sub-10 s gaps).

---

### Task 7: Docs and final review

**Files:**
- Modify: `docs/PHASE3.md`:
  - "How it works": diagram lines for the browser stream and `SetLive`/`LiveSample`.
  - A rule paragraph: never stored, who counts as watching, TTL, one stream per tab, heartbeat 20 s / 45 s.
  - The "Where" table: `metric_hub.go`, `metrics_watch.go`, `metrics.proto`, `live-metrics-provider.tsx`.
  - Install: 0.3.0.
  - Progress: (4) ✅ with the VM results.
- Modify: `PLAN.md`: tick 4; "Next" → 4b.
- Modify: `docs/BACKEND.md`, if Task 1 didn't cover it all.

- [x] **Step 1:** Update the docs as listed. Commit message: `docs: live connections Step 4 done (browser live stream, agent 0.3.0)`.
- [x] **Step 2:** Final review (2026-12-15). Core path OK. Findings recorded below — Important ones before 4b; Minors can wait / ride with 4b.

**Review findings (fix later — do not lose):**

Important (before 4b):
1. Root `.env` timing overrides are ignored: `timings.go` reads env in `init()`, but `godotenv` loads later in `main()`. Load timings after godotenv.
2. A transient DB error on the watch session recheck is treated as Unauthenticated; the frontend then stops reconnecting forever. Only real auth failures should be terminal; retry on transient errors.

Minor (can wait / with 4b):
3. Live samples are fan-out to every watcher of the resource, including tabs on 24h/7d/30d (`live=false`) → wrong “Live” label on that tab. Skip live events when `!w.live`.
4. “Live” label can stay stale for up to ~20 s after live samples stop (only recomputed on message). Timer to drop to “updating” after `liveStatusWindowMs`.
5. Background tab shows “Updating every 15 s” while stream is closed and poll is off — label/consistency only.
6. A stalled browser can leave the watch handler blocked in `stream.Send` (hub already dropped it); bounded by TCP. Write deadline / send timeout.
7. Agent live edges: ticker recreated on every SetLive renew (up to 2 s gap); `liveOut` not drained on turn-off (stale samples); late SetLive after Unwatch can re-arm until TTL.
8. Live samples skip the stored-path time bounds (future skew / max age) that ingest applies.
9. Docs note: plain HTTP/1.1 ≈ 6 connections per origin; many live tabs can queue other API calls (HTTPS+HTTP/2 fixes).
10. Rare reconnect race: invalidate-before-subscribe can miss a stored batch while poll is off. Re-fetch after first stream message.
