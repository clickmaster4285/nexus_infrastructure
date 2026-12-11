# Live connections · Step 3: Agent ↔ API on gRPC (implementation plan)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The agent talks to the API over one long-lived gRPC stream that it opens itself. Batches are acked on the stream and removed from the disk buffer only after the ack. A revoke or delete closes the stream within about 2 s, a dead connection is noticed within about 1 min, and the upgrade from 0.1.x needs no re-enroll.

**Architecture:** One `.proto` file lives in a new Go module, `backend/proto`, with its generated Go code beside it. `backend/core` and `backend/agent` both use it through a `replace` directive. The core serves `nexus.agent.v1.AgentService` (`Enroll` unary, `Connect` bidi) with `connectrpc.com/connect`, on the same port as REST, using HTTP/1.1 and h2c (`http.Server.Protocols`). Ingest, inventory and enroll logic are pulled out of the REST handlers so both transports share them until REST `/agent/v1/*` is removed in the last task. An in-process hub records the open streams per resource, so revoke, delete and re-enroll can close them. On the agent, `internal/client` becomes the Connect client. The runner splits into a sampler (every 15 s, into the disk buffer) and a sender (one stream, one batch in flight, drains back to back). The disk buffer keeps its JSON-lines format.

**Tech Stack:** Go 1.27 · `connectrpc.com/connect` · `google.golang.org/protobuf` · buf + protoc-gen-go + protoc-gen-connect-go (installed in Task 1) · chi (REST stays) · pgx/sqlc (no new query, no migration).

**Spec:** [docs/superpowers/specs/2026-12-07-live-connections-design.md](../specs/2026-12-07-live-connections-design.md), section "Step 3: Agent ↔ API on gRPC" (approved 2026-12-09). Step 2 final review (2026-12-10): findings 1–4 and the "For Step 3" notes are folded in here, as the owner decided on 2026-12-10. Step 2 ledger: [.superpowers/sdd/2026-12-09-live-connections-step2-disk-buffer/progress.md](../../../.superpowers/sdd/2026-12-09-live-connections-step2-disk-buffer/progress.md).

## Global Constraints

- **One port** (spec): REST, gRPC and later Connect for the browser all run on `PORT`. Server `Protocols`: HTTP/1 + unencrypted HTTP/2. Dev runs on `:5099`. Never touch `:5000`; ask the owner to restart it.
- **No migration in this step.** If one turns out to be needed, write it and give the owner the goose command. Never run goose.
- **Identity comes from the key only** (`authorization: Bearer <key>` in the stream's request headers, checked when the stream opens with `GetLiveAgentByKeyHash`). `resource_id` is never read from a message.
- **Ack before delete:** a batch is committed in the buffer only after its `Ack`. On reconnect, everything un-acked is resent. Step 1 makes resends harmless.
- **Order:** batches go out in **buffer order** (cursor), one in flight at a time, and are matched to acks by `seq`. Never sort or ack by sample time, because the clock can jump backwards.
- **Time on the wire:** `int64 time_ms` (Unix milliseconds) = `wire.Sample.Time.UnixMilli()`. A resend carries the identical value.
- **Only an explicit `Ack.rejected` drops a batch** (the server found it invalid: the same rules as today's 400). Every stream or RPC error other than `Unauthenticated` (Unavailable, ResourceExhausted, NotFound, Internal, network) means back off and keep the data. (Step 2 review #2.)
- **Sizes:** the server reads at most **1 MiB** per message (`connect.WithReadMaxBytes(1 << 20)`). The agent keeps each encoded `AgentMessage{Batch}` ≤ **900 000 bytes** (`proto.Size`) and ≤ **5000 values**, halving `maxValues` until it fits.
- **Timing values (spec bounds; values chosen by the planner):** HTTP/2 pings on both sides `SendPingTimeout: 20 s`, `PingTimeout: 15 s`. Server key recheck every **60 s**. Agent ack timeout **30 s**. Reconnect backoff as today (1 s doubling to 60 s, ±20 % jitter), reset after an ack. While unauthenticated: wait **60 s**, rereading the key file every tick. Buffer `Open` retried every **60 s** while it's unavailable (review #4).
- **No duplicate primitives:** `wire` stays the agent's JSON buffer format; protobuf types appear only at the client edge (`wire/proto.go`). On the server, the REST and gRPC handlers call the same `validateSamples` / `ingestSamples` / `inventory.fields()` / `enrollInTx`.
- **Agent version `0.2.0`** (`-ldflags "-X main.version=0.2.0"`). Upgrade = replace the binary and restart; `/etc/nexus-agent/config.yaml`, `agent.key` and `buffer/` keep working. CLI and install commands stay the same (`enroll --url … --token … --insecure-http`, `install-service`).
- **Plain http stays allowed only with `--insecure-http`** (config `InsecureHTTP`). For `http://` the agent uses h2c; for `https://` normal HTTP/2 over TLS.
- **Generated code is committed** (`backend/proto/gen/…`) so builds need no buf. Regenerate with `cd backend/proto && buf generate`. TypeScript generation is Step 4, not here.
- **No tests in the repo.** Scratch tests live in `/tmp/claude-1000/s/294197643986/scratchpad/ls3/` and run with `go test -overlay /tmp/claude-1000/s/294197643986/scratchpad/ls3/overlay.json`. They are overlaid as `<pkg dir>/zz_ls3_<topic>_test.go`. DB tests use a throw-away `T3-ls3-…` site and delete their rows in `t.Cleanup`. `DATABASE_URL='postgres://nexus:nexus@localhost:5433/nexus?sslmode=disable'`.
- **Don't delete files:** list them for the owner. **The owner commits:** give a commit message at the points marked. **After each task:** list every changed file with before → now → why, short. Stop after each task.

## Review Focus

1. **A revoked agent keeps writing over a stream opened before the revoke** (spec anti-goal) → the stream closes within ~2 s of the revoke, delete or re-enroll, and within 60 s even if the hub was bypassed (revoke straight in SQL). Tests: `TestStreamRevokeCloses`, `TestStreamDeleteCloses`, `TestStreamRecheckCloses` (Task 3).
2. **Disk full after a long outage** (Push fails while a backlog sits on disk) → the backlog is still sent and acked, and the new unbuffered samples go out too (held in memory, max 40). Test: `TestRunnerPushFailsBacklogStillSent` (Task 5).
3. **A proxy or half-deployed API answers with a non-auth error** (NotFound, ResourceExhausted, Unavailable) → nothing is dropped from the buffer; it's resent after recovery. Test: `TestRunnerOtherErrorsKeepData` (Task 5).
4. **The stream dies between "server stored the batch" and "agent got the Ack"** → after reconnect the same samples go again with identical `time_ms`, and the server counts them as duplicates. Tests: `TestRunnerResendAfterDisconnect` (Task 5), `TestStreamBatchAck` resend half (Task 2).
5. **After a long outage the backlog drains in seconds, not one batch per 15 s tick**, and in buffer order even when the clock jumped backwards. Tests: `TestRunnerDrainsBackToBack`, `TestRunnerOrderByBuffer` (Task 5).

---

### Task 1: The contract and generated code

**Files:**
- Create: `backend/proto/go.mod` (module `github.com/clickmaster4285/nexus_infrastructure/backend/proto`, go 1.27.4)
- Create: `backend/proto/buf.yaml`, `backend/proto/buf.gen.yaml`
- Create: `backend/proto/nexus/agent/v1/agent.proto`
- Generate: `backend/proto/gen/nexus/agent/v1/agent.pb.go`, `backend/proto/gen/nexus/agent/v1/agentv1connect/agent.connect.go`
- Modify: `backend/core/go.mod`, `backend/agent/go.mod` (require `…/backend/proto v0.0.0` + `replace …/backend/proto => ../proto`, plus `connectrpc.com/connect`, `google.golang.org/protobuf`)
- Modify: `docs/BACKEND.md` (tools table: buf, protoc-gen-go, protoc-gen-connect-go with install commands; folder tree: `backend/proto`)

**Interfaces:**
- Produces (Go package `agentv1`, import `…/backend/proto/gen/nexus/agent/v1`; Connect package `agentv1connect`):

```proto
syntax = "proto3";
package nexus.agent.v1;
option go_package = "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1;agentv1";

service AgentService {
  rpc Enroll(EnrollRequest) returns (EnrollResponse);
  // One long-lived stream per agent. Key in the "authorization: Bearer" header.
  rpc Connect(stream AgentMessage) returns (stream ServerMessage);
}

message Value     { string name = 1; string device = 2; double value = 3; }
message Sample    { int64 time_ms = 1; repeated Value values = 2; }   // Unix ms; a resend carries the same value
message Disk      { string mount = 1; uint64 total_bytes = 2; }
message Inventory {
  string hostname = 1; string os = 2; string kernel = 3; string cpu_model = 4;
  int32 cpu_cores = 5; uint64 memory_bytes = 6; string primary_ip = 7;
  repeated string ips = 8; repeated string macs = 9; repeated Disk disks = 10;
  string vendor = 11; string model = 12; string agent_version = 13;
}
message EnrollRequest  { string token = 1; string machine_id = 2; string agent_key = 3; string version = 4; Inventory inventory = 5; }
message EnrollResponse { string agent_id = 1; string agent_key = 2; string resource_id = 3; int32 interval_seconds = 4; }

message Hello { string version = 1; }
message Batch { uint64 seq = 1; repeated Sample samples = 2; }
// Step 4 adds LiveSample as field 4. Old servers and agents ignore unknown oneof fields.
message AgentMessage { oneof msg { Hello hello = 1; Batch batch = 2; Inventory inventory = 3; } }

// rejected = the batch is invalid and must be dropped (never retried); reason says why.
message Ack { uint64 seq = 1; uint32 accepted = 2; uint32 duplicates = 3; uint32 dropped = 4; bool rejected = 5; string reason = 6; }
// Step 4 adds SetLive as field 2.
message ServerMessage { oneof msg { Ack ack = 1; } }
```

- [ ] **Step 1: Install the tools.** `go install github.com/bufbuild/buf/cmd/buf@latest`, `go install google.golang.org/protobuf/cmd/protoc-gen-go@latest`, `go install connectrpc.com/connect/cmd/protoc-gen-connect-go@latest`. Expected: `buf --version` prints a version, and both plugins are in `~/go/bin`.
- [ ] **Step 2: Write `buf.yaml` (v2, lint `STANDARD`), `buf.gen.yaml` (v2; local plugins `protoc-gen-go` and `protoc-gen-connect-go`, `out: gen`, `opt: paths=source_relative`), and `agent.proto` as above.**
- [ ] **Step 3: Lint and generate.** `cd backend/proto && buf lint && buf generate && go mod tidy && go build ./...` → no output, no error.
- [ ] **Step 4: Wire both modules.** Add the `replace …/backend/proto => ../proto` line to `backend/core/go.mod` and `backend/agent/go.mod`. Don't run `go mod tidy` yet: nothing imports the package, so tidy would drop the require. Tasks 2 and 5 run `go get …/backend/proto` and `go mod tidy` once they import it. Expected: `go build ./...` still passes in both.
- [ ] **Step 5: Add the BACKEND.md lines** (tools and the `backend/proto` folder, one line each on why).

---

### Task 2: The core serves `AgentService` (enroll + stream), same port

**Files:**
- Create: `backend/core/internal/api/agent_grpc.go` (service: `Enroll`, `Connect`, proto ↔ internal conversion)
- Modify: `backend/core/internal/api/agent_ingest.go`: extract `validateSamples` and `ingestSamples`; `handleAgentMetrics` calls them (behaviour unchanged)
- Modify: `backend/core/internal/api/agent_auth.go`: extract `authAgentKey` and `touchAgent`; `requireAgent` calls them
- Modify: `backend/core/internal/api/agent_enroll.go`: extract `enroll(ctx, pool, body) (enrollResponse, error)` from `handleAgentEnroll`; the REST handler maps its errors to HTTP as today
- Modify: `backend/core/internal/api/router.go`: `NewRouter` returns an `http.ServeMux`; the AgentService path goes straight to the Connect handler (no chi Logger/CORS), and `/` goes to chi
- Modify: `backend/core/cmd/server/main.go`: `http.Server{Addr, Handler, ReadHeaderTimeout: 10 * time.Second, Protocols: HTTP1+UnencryptedHTTP2, HTTP2: &http.HTTP2Config{SendPingTimeout: 20 * time.Second, PingTimeout: 15 * time.Second}}`. Keep `WriteTimeout` 0 (streams are long).
- Test: `ls3/zz_ls3_grpc_test.go` → `backend/core/internal/api/`

**Interfaces:**
- Consumes: `agentv1`, `agentv1connect` (Task 1).
- Produces (package `api`, used by Task 3 and the REST handlers):
  - `func authAgentKey(ctx context.Context, q *sqlc.Queries, rawKey string) (agentIdentity, error)`: `errAgentUnauthorized` for missing, unknown or revoked keys and deleted resources
  - `func touchAgent(ctx context.Context, q *sqlc.Queries, id agentIdentity)`: the existing 10 s throttle
  - `func validateSamples(samples []metricSample) error`: the same rules and messages as today's 400s
  - `func ingestSamples(ctx context.Context, q *sqlc.Queries, resourceID pgtype.UUID, samples []metricSample, now time.Time) (accepted, duplicates, dropped int, err error)`
  - `type agentService struct{ pool *pgxpool.Pool }` implementing `agentv1connect.AgentServiceHandler`
- Enroll errors → Connect codes: `enrollError` 401 → `CodeUnauthenticated`, 409 (and unique violation) → `CodeAlreadyExists`, 400 → `CodeInvalidArgument`, anything else → `CodeInternal` ("could not enroll agent"). The message stays the same text as today.
- Stream rules: authenticate from `stream.RequestHeader()` before the first `Receive` (fail → `CodeUnauthenticated`). `touchAgent` on open and on every message. `Hello` → log the version. `Batch` → `validateSamples` fails → `Ack{seq, rejected: true, reason}`, and the stream stays open; DB error → return `CodeUnavailable` (the stream ends and the agent resends); OK → `Ack{seq, accepted, duplicates, dropped}`. `Inventory` → `fields()` + `UpdateResourceInventory`; on a DB error, log and continue (no ack for inventory). Handler options: `connect.WithReadMaxBytes(1 << 20)`, `connect.WithRecover(...)`.

- [ ] **Step 1: Write the scratch tests.** Helpers: `newLS3Agent(t, pool) (resourceID pgtype.UUID, rawKey string)` creates a `T3-ls3-<unix>` site (`CreateSite`), a resource (`CreateAgentResource`) and an agent (`CreateAgent`, `key_hash = hashToken(raw)`); cleanup deletes `metric_points`, `agents`, `resources` and `sites` rows for it. `startLS3Server(t, pool) string` starts `httptest.NewUnstartedServer(NewRouter(pool))` with `Config.Protocols` = HTTP1 + unencrypted HTTP2 and returns its URL. `ls3Client(url)` = `agentv1connect.NewAgentServiceClient(h2cHTTPClient, url, connect.WithGRPC())`.
  - `TestSamePortHTTP1AndGRPC`: `GET /health` with a plain HTTP/1.1 client → 200, and `Connect` on the same URL works.
  - `TestStreamBadKey`: header `Bearer nope` → the first `Receive` error has `connect.CodeOf(err) == connect.CodeUnauthenticated`.
  - `TestStreamBatchAck`: `Batch{seq: 7}` with 2 samples × 3 values (times now−1 min, whole ms) → `Ack{seq 7, accepted 6, duplicates 0, dropped 0}`. The same samples as `seq 8` → `Ack{8, 0, 6, 0}`. Row count for the resource = 6.
  - `TestStreamRejectsInvalid`: a batch with name `Bad Name` → `Ack{rejected: true}`, `reason == "invalid metric name"`. A valid batch next on the same stream → acked normally.
  - `TestStreamDropsOld`: one sample at now − 26 h → `Ack{accepted 0, dropped 3}`.
  - `TestStreamInventory`: `Inventory{hostname: "ls3-host", primary_ip: "10.9.9.9"}` → within 2 s `resources.hostname = 'ls3-host'`.
  - `TestStreamTouchesLastSeen`: after the stream opens, `resources.last_seen_at` is within 5 s of now.
  - `TestStreamMessageTooBig`: a batch whose encoded size is > 1 MiB → stream error `CodeResourceExhausted`, and nothing is stored.
  - `TestEnrollGRPCBadToken`: `Enroll{token: "x", machine_id: 32 hex}` → `CodeUnauthenticated`, message `invalid or expired enrollment token`.
  - `TestEnrollGRPC`: a fresh `CreateEnrollmentToken` for the T3 site (hash of a raw token, expires in 1 h) → the response has a non-empty `agent_key` and `resource_id`, and that key opens a stream whose batch is acked.
  - `TestRESTAgentStillWorks`: `POST /agent/v1/metrics` with the key → 200 `{"accepted":3,…}` (REST stays until Task 7).
- [ ] **Step 2: Run them and see them fail** (compile error: `agentService` undefined). `cd backend/core && DATABASE_URL=… go test -overlay /tmp/claude-1000/s/294197643986/scratchpad/ls3/overlay.json ./internal/api -run 'TestSamePort|TestStream|TestEnrollGRPC|TestRESTAgent' -v -count=1`
- [ ] **Step 3: Extract the shared functions** (`authAgentKey`, `touchAgent`, `validateSamples`, `ingestSamples`, `enroll`) and make the REST handlers call them.
- [ ] **Step 4: Implement `agent_grpc.go`, the `NewRouter` mux and `main.go`'s `http.Server`** as specified above.
- [ ] **Step 5: Run them and see them pass.** The same command → all PASS. Also `go vet ./...` → clean.
- [ ] **Step 6: Run it on `:5099`.** `cd backend/core && PORT=:5099 go run ./cmd/server`, then `curl -s localhost:5099/health` → `{"db":"up","ok":true}`. The browser still works against `:5000` (untouched).

---

### Task 3: Revoke, delete and re-enroll close the stream

**Files:**
- Create: `backend/core/internal/api/agent_hub.go`
- Modify: `backend/core/internal/api/agent_grpc.go` (register on open; select on the hub signal, the recheck ticker and incoming messages)
- Modify: `backend/core/internal/api/enrollment_tokens.go` (`handleRevokeResourceAgent`: after the revoke, `agentStreams.closeResource(id)`)
- Modify: `backend/core/internal/api/resources.go` (`handleDeleteResource`: after a successful soft delete, the same)
- Modify: `backend/core/internal/api/agent_enroll.go` (after a committed enroll, `closeResource(resourceID)`: the old key was revoked in the transaction, line ~253)
- Test: `ls3/zz_ls3_hub_test.go` → `backend/core/internal/api/`

**Interfaces:**
- Consumes: `agentService`, `authAgentKey` (Task 2).
- Produces:
  - `type agentHub struct` with `func (h *agentHub) register(resourceID string) (closed <-chan struct{}, unregister func())` and `func (h *agentHub) closeResource(resourceID string)`. Several streams per resource are allowed (a reconnect can overlap the old stream). `closeResource` closes all of them, and unregister is idempotent.
  - `var agentStreams = newAgentHub()` (package-level, like `lastTouch`).
  - `var agentRecheckEvery = 60 * time.Second` (a test hook).
- On close or a failed recheck, the handler returns `connect.NewError(connect.CodeUnauthenticated, errors.New("agent key revoked"))`. A recheck that fails with a DB error is logged and ignored (the next recheck decides).
- Receiving runs in its own goroutine feeding a channel, so the handler can `select` on it. When the handler returns, the request body closes and that goroutine ends.

- [ ] **Step 1: Write the tests.**
  - `TestHubCloseResource` (no DB): register 2 streams for `r1` and 1 for `r2`; `closeResource("r1")` → both `r1` channels closed, `r2` open; calling `unregister` twice doesn't panic.
  - `TestStreamRevokeCloses`: open a stream, get one ack, then call `handleRevokeResourceAgent(pool)` through `httptest` with a chi route context `id = resourceID` → the next `Receive` returns `CodeUnauthenticated` within **2 s**, and a batch sent after that is not stored.
  - `TestStreamDeleteCloses`: the same with `handleDeleteResource(pool)`.
  - `TestStreamRecheckCloses`: `agentRecheckEvery = 500 * time.Millisecond`; revoke straight in SQL (`UPDATE agents SET revoked_at = now() …`, no hub) → `CodeUnauthenticated` within 2 s.
  - `TestStreamNewKeyAfterRevoke`: after the revoke, a fresh agent row for the same resource (new key) can open a stream and get acks (the hub doesn't block new streams).
- [ ] **Step 2: Run them and see them fail.** `… go test -overlay …/ls3/overlay.json ./internal/api -run 'TestHub|TestStream' -v -count=1` → compile error or timeout failures.
- [ ] **Step 3: Implement the hub and the hooks** as specified.
- [ ] **Step 4: Run all Task 2 + 3 tests and see them pass**, plus `go vet ./...`.
- [ ] **Step 5: Hand over.** Ask the owner to restart `:5000` with the new core. REST `/agent/v1/*` still works, so the VM's agent 0.1.2 keeps reporting. Check: the 1h chart keeps moving after the restart. **Commit message** for Tasks 1–3: `feat(core): agent gRPC service on the REST port (enroll + stream, revoke closes it)` + 2–3 lines of why.

---

### Task 4: Buffer recovers from a missing or short segment (Step 2 review #3)

**Files:**
- Modify: `backend/agent/internal/buffer/buffer.go` (`Batch`)
- Test: `ls3/zz_ls3_buffer_test.go` → `backend/agent/internal/buffer/`

**Interfaces:**
- Consumes/produces: the buffer API is unchanged (`Open/DefaultOptions/Push/Batch/Commit/Prune/Len/Close`).
- Behaviour: when `Batch` fails to read segment `i` because it's gone (`os.ErrNotExist`) or has fewer lines than the index says (`io.ErrUnexpectedEOF` or a short read), it re-scans that one segment with `scanSegment`. A missing file is removed from the index (for `segs[0]`, `acked` moves on as in `dropFirst`). A short file gets its index entry replaced. Log once: `buffer: segment <name> missing|shorter than expected, <n> samples lost`. Then `Batch` retries once. If it still fails, return the error as today.

- [ ] **Step 1: Write the tests.**
  - `TestBatchSegmentDeleted`: options `SegmentBytes: 2 KiB`; push 30 samples (several segments); `os.Remove` the **second** segment behind the buffer's back → `Batch(5000)` returns no error and samples only from the remaining segments, in order. `Len()` dropped by the missing segment's count. After `Commit` plus more pushes, everything goes on normally.
  - `TestBatchSegmentTruncated`: truncate the first unsent segment to half its size (cut mid-line) → `Batch` returns no error and only whole lines. The next `Batch` after `Commit` continues with the next segment.
  - `TestBatchFirstSegmentDeleted`: remove `segs[0]` (it has acked lines) → no error; `acked` now names the next segment; a reopen (`Close` + `Open`) gives the same `Len()`.
- [ ] **Step 2: Run them and see them fail.** `cd backend/agent && go test -overlay /tmp/claude-1000/s/294197643986/scratchpad/ls3/overlay.json ./internal/buffer -run 'TestBatchSegment|TestBatchFirst' -v -count=1` → FAIL (Batch returns an error).
- [ ] **Step 3: Implement** as specified.
- [ ] **Step 4: Run them and see them pass**, plus the whole buffer package's existing behaviour: `go test -overlay … ./internal/buffer -count=1 -timeout 5m` → ok. (The Step 2 scratch tests are gone with the old scratchpad. Only the ls3 tests run.)

---

### Task 5: The agent on the stream

**Files:**
- Rewrite in place: `backend/agent/internal/client/client.go` (the Connect client; `/agent/v1` REST calls removed)
- Create: `backend/agent/internal/wire/proto.go` (conversions)
- Rewrite in place: `backend/agent/internal/runner/runner.go` (sampler + sender)
- Modify: `backend/agent/cmd/nexus-agent/main.go` only if `client.New` changes signature (pass `cfg.InsecureHTTP`)
- Test: `ls3/zz_ls3_runner_test.go` → `backend/agent/internal/runner/`; `ls3/zz_ls3_wire_test.go` → `backend/agent/internal/wire/`

**Interfaces:**
- Consumes: `agentv1`, `agentv1connect` (Task 1); the buffer API (Task 4).
- Produces:
  - `wire`: `func SampleToProto(s Sample) *agentv1.Sample` (`TimeMs = s.Time.UnixMilli()`), `func InventoryToProto(v Inventory) *agentv1.Inventory`, `func EnrollToProto(r EnrollRequest) *agentv1.EnrollRequest`, `func EnrollFromProto(r *agentv1.EnrollResponse) EnrollResponse`.
  - `client`: `func New(baseURL, key string) *Client` (h2c transport for `http://`, HTTP/2 over TLS for `https://`; both with `HTTP2: &http.HTTP2Config{SendPingTimeout: 20 * time.Second, PingTimeout: 15 * time.Second}`; no overall `http.Client.Timeout`; `connect.WithGRPC()`). `func (c *Client) Enroll(ctx, wire.EnrollRequest) (wire.EnrollResponse, error)` (30 s ctx timeout inside). `func (c *Client) Open(ctx context.Context) *Stream` (sets `authorization: Bearer <c.Key>`). `Stream.Send(*agentv1.AgentMessage) error`, `Stream.Receive() (*agentv1.ServerMessage, error)`, `Stream.Close() error`. Errors: `errors.Is(err, client.ErrUnauthorized)` is true for `CodeUnauthenticated`. `ErrRejected` is removed (rejection is now `Ack.rejected`).
  - `runner`: `Run(ctx, cfg, c, col, version) error`, same signature as today.
- Runner shape (two goroutines inside `run`):
  - **Sampler** (ticker `interval`): `Prune` → `Sample` → `Push`. If Push fails (or the buffer is unavailable), append to an in-memory `unbuffered` list capped at **40 samples** (the oldest drop, logged at most once a minute). Then signal the sender without blocking (`chan struct{}` of size 1). While `q == nil`, try `buffer.Open` every `bufferRetryEvery` (60 s).
  - **Sender**: loop { connect → send `Hello{version}` → send `Inventory` → drain }. **Drain:** `Batch(maxValues)` is **always** called (independent of Push). Append `unbuffered` samples if they fit the limits. If both are empty, wait for the signal, the inventory timer (check 5 min, send on hash change or hourly) or a stream error. Shrink until `proto.Size` ≤ 900 000. Send `Batch{seq: ++seq}` and wait for the `Ack` with the same seq (30 s timeout → treat as a stream error). On ack: commit the cursor and remove the sent unbuffered samples; `rejected` → log `batch rejected and discarded: <reason>` and commit just the same; `dropped > 0` → the existing clock warning. Then **loop at once** (back to back).
  - **Errors:** `ErrUnauthorized` → log as today, wait `unauthorizedWait` (60 s) rereading the key file every `interval`, and reconnect at once when it changes. Anything else → `backoffFn`, reconnect. The backoff resets after an ack. The sampler keeps running in every state.
  - Test hooks (vars): `intervalOverride`, `backoffFn`, `readKey`, `unauthorizedWait`, `bufferDir`, `bufferRetryEvery`, `ackTimeout`, `maxBatchBytes`, `pushSample` (wraps `q.Push`).

- [ ] **Step 1: Write the wire test.** `TestSampleToProtoWholeMillis`: time `2026-12-10T10:00:00.123456789Z` → `TimeMs == 1796896800123`. Also `time.UnixMilli(TimeMs).Equal(s.Time.Truncate(time.Millisecond))`.
- [ ] **Step 2: Write the runner tests** against a fake `AgentServiceHandler` served by `httptest` with h2c (no DB). The fake records batches and can be told to: close before acking, reject, fail with a given code, demand key B.
  - `TestRunnerAckCommits`: 3 ticks (`intervalOverride` 50 ms) → the fake got ≥ 3 samples, and `Len()` of the buffer reaches 0.
  - `TestRunnerDrainsBackToBack`: prefill the buffer dir with 2000 samples × 17 values (≥ 7 batches), interval 1 h → all 2000 arrive within **2 s**, seqs strictly increasing, samples in push order.
  - `TestRunnerOrderByBuffer`: push samples whose times go 10:00, 10:01, 09:59 (clock jump) → the fake receives them in that push order.
  - `TestRunnerResendAfterDisconnect`: the fake stores the first batch, then closes the stream without an ack → after the reconnect the same samples arrive again with identical `time_ms`, then are acked; `Len()` → 0.
  - `TestRunnerRejectedDropped`: the fake acks the first batch with `rejected: true, reason: "invalid metric name"` → those samples are never sent again, and the next samples flow.
  - `TestRunnerOtherErrorsKeepData`: for each of `CodeNotFound`, `CodeResourceExhausted`, `CodeUnavailable`, the fake fails the stream twice, then works → every buffered sample still arrives (none lost).
  - `TestRunnerPushFailsBacklogStillSent`: 100 samples on disk, then `pushSample` always fails, and the fake comes up → the 100 backlog samples **and** the new unbuffered ones arrive.
  - `TestRunnerUnauthenticatedRereadsKey`: the fake accepts only key B; the agent starts with A; `readKey` returns B after 200 ms (`unauthorizedWait` 1 h) → the stream with B is up within 1 s, and the samples buffered meanwhile arrive.
  - `TestRunnerBufferOpenRetry`: `bufferDir` is a file path (Open fails), `bufferRetryEvery` 100 ms, then it's replaced by a real dir → samples are buffered (a segment file appears) and delivered.
  - `TestRunnerBatchSizeGuard`: samples whose 17 values have 120-char device names → every received `Batch` has `proto.Size(&AgentMessage{Batch}) ≤ 900 000`, and all samples arrive.
  - `TestRunnerInventoryFirst`: on every (re)connect the fake sees `Hello`, then `Inventory`, before any `Batch`.
- [ ] **Step 3: Run them and see them fail** (compile errors). `cd backend/agent && go test -overlay /tmp/claude-1000/s/294197643986/scratchpad/ls3/overlay.json ./internal/runner ./internal/wire -v -count=1 -timeout 5m`
- [ ] **Step 4: Implement `wire/proto.go`, `client.go` and `runner.go`** as specified. `go vet ./...` must be clean.
- [ ] **Step 5: Run them and see them pass.** Then run with `-race` once: `go test -race -overlay … ./internal/runner -count=1` → ok.
- [ ] **Step 6: Build 0.2.0.** `cd backend/agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=0.2.0" -o /tmp/claude-1000/s/294197643986/scratchpad/ls3/nexus-agent ./cmd/nexus-agent` → `version` prints `0.2.0`.

---

### Task 6: Dev run, owner restart, VM upgrade and checks

**Files:** none (only checks). Results go into Task 7's docs.

- [ ] **Step 1: Dev run against `:5099`.** Core on `:5099`. A throw-away agent with `NEXUS_AGENT_ROOT=/tmp/claude-1000/s/294197643986/scratchpad/ls3/root` enrolled into a `T3-ls3` site with a token created through the API. `nexus-agent run` for 1 min → the rows appear and the journal/stdout shows no errors. Stop `:5099` for 30 s → the agent logs a backoff; start it → the gap fills and `TestNoExistingDuplicates` = 0. Clean up the dev rows (delete via the UI or list them for the owner).
- [ ] **Step 2: Owner restarts `:5000`** with the Task 1–5 core (if it isn't already restarted from Task 3).
- [ ] **Step 3: Owner upgrades the VM** (0.1.2 → 0.2.0, no re-enroll):
  ```
  scp /tmp/claude-1000/s/294197643986/scratchpad/ls3/nexus-agent server@192.168.122.212:~
  ssh -t server@192.168.122.212 'sudo install -m 0755 ~/nexus-agent /usr/local/bin/nexus-agent && sudo systemctl restart nexus-agent && /usr/local/bin/nexus-agent version'
  ```
  Expected: `0.2.0`, the chart keeps moving, and the agent panel shows 0.2.0.
- [ ] **Step 4: Owner runs the checks** (each followed by the duplicate and gap scratch checks, `ls1/zz_ls1_dup_test.go` and `zz_ls1_gap2_test.go`):
  1. Step G checks **1–7** from [docs/PHASE3.md](../../PHASE3.md) "Done when" (check 4 now really on the VM: stop `:5000` 2–3 min → no gap).
  2. **Revoke in the UI** → the VM journal shows the stream closed (`agent key rejected`) within ~2 s, and no new points arrive. Re-enroll → same resource, history kept.
  3. **Network cut:** `sudo iptables -I OUTPUT -d 192.168.88.36 -j DROP` on the VM for 2 min, then `sudo iptables -D OUTPUT -d 192.168.88.36 -j DROP` → the VM journal logs the lost stream within ~1 min (pings), the API stops counting it online after ~60 s, and after the reconnect: no gap, 0 duplicates.
  4. **Footprint:** `systemctl status nexus-agent` memory < 30 MB.

---

### Task 7: Remove REST `/agent/v1/*`, write it down

**Files:**
- Modify: `backend/core/internal/api/router.go` (remove the `/agent/v1` route group)
- Modify: `backend/core/internal/api/agent_ingest.go`, `agent_auth.go`, `agent_enroll.go` (remove `handleAgentMetrics`, `handleAgentInventory`, `handleAgentEnroll`, `requireAgent`; keep the shared functions and JSON types still used, and drop the ones no longer used)
- Modify: `docs/PHASE3.md`: "How it works" (the diagram lines become the stream; a rule paragraph on the stream: ack before delete, revoke closes it, pings, sizes; plus the spec's note for the TLS work: a future reverse proxy must pass HTTP/2 (h2c) and must not buffer streams); the "Where" table (`backend/proto`, `agent_grpc.go`, `agent_hub.go`); the install guide (upgrade block version note); the to-do line (3) ✅ with the VM results; the reviewer's #3/#4 noted as done
- Modify: `PLAN.md`: tick "3 Agent ↔ API on a gRPC stream"; "Next" → Step 4
- Modify: `docs/superpowers/specs/2026-12-07-live-connections-design.md`: nothing, unless a decision changed during the build (then one line)

- [ ] **Step 1: Check nothing calls REST agent routes any more.** `grep -rn "/agent/v1" backend frontend/src` → only docs/comments (the frontend never calls them).
- [ ] **Step 2: Remove the routes and dead handlers.** `go build ./... && go vet ./...` → clean. Re-run the Task 2 + 3 scratch tests without `TestRESTAgentStillWorks` → PASS. Add `TestRESTAgentGone`: `POST /agent/v1/metrics` → 404.
- [ ] **Step 3: Owner restarts `:5000`.** The VM (0.2.0) keeps reporting, since it never used REST.
- [ ] **Step 4: Update the docs** as listed.
- [ ] **Step 5: Give the commit messages.** Agent (Tasks 4–5): `feat(agent): stream metrics over gRPC with acks (0.2.0)` + why. Cleanup + docs (Task 7): `refactor(core): drop REST agent routes; docs: live connections Step 3 done` + why.
- [ ] **Step 6: Final review** (one reviewer) of all Step 3 commits.
