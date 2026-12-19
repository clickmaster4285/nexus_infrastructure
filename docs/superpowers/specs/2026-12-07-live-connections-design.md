# Live connections: no duplicates, disk buffer, agent on gRPC, live browser updates

Date: 2026-12-07 · Branch: `mod/sites` · Comes after Phase 3 Step 3a (all 8 checks passed, [docs/PHASE3.md](../../PHASE3.md)) and before Step 3b (alert rules).

## Why

The owner wants every connection in Nexus to be **faster, more reliable, accurate and consistent**, and wants the transport decided **now**, so it isn't rebuilt and every check retested later. A second reason: a later feature will **run commands on a server from the browser** (a terminal-like view). The server must be able to reach the agent for that, and the agent must still open no port.

Today (Step 3a):
- The agent POSTs JSON to `/agent/v1/metrics` every 15 s ([agent_ingest.go](../../../backend/core/internal/api/agent_ingest.go)). Unsent samples wait in a **RAM** queue, max 10 min ([buffer.go](../../../backend/agent/internal/buffer/buffer.go), [runner.go:22](../../../backend/agent/internal/runner/runner.go#L22)).
- The browser re-asks every 15 s ([useMetrics.ts](../../../frontend/src/hooks/useMetrics.ts)). The "Agent offline" badge appears after 60 s without a report.

Problems found:
1. **Doubles:** if the API saves a batch but its reply is lost, the agent resends and the points are stored twice. `metric_points` has no unique key ([20261203090000_timescale_metrics.sql:7-13](../../../backend/core/migrations/20261203090000_timescale_metrics.sql#L7-L13)). Averages and charts are then wrong. (Checked 2026-12-07: 0 duplicates exist today.)
2. **Lost data:** an agent or host restart while the API is down loses everything in the RAM queue. Outages over 10 min lose their oldest part.
3. **Slow / one-way:** charts are up to 15 s late. The server cannot send anything to the agent.

## Goals

1. A resent batch is never stored twice.
2. Samples survive an agent restart or host reboot while the API is down, for up to **24 h** of outage.
3. Agent ↔ API runs over **one long-lived gRPC stream** that the agent opens. The API can send messages down it (acks now, commands later).
4. The resource detail page shows new points **about 1 s** after the agent sends them, with no 15 s polling. While someone is watching that page, a CPU spike shows on it in **about 2–3 s** (live-only 2 s sampling, Step 4), without storing extra rows.
5. Built and tested **one step at a time**, in the order below, each step finished and checked before the next starts.

## Non-goals (this design)

- Running commands on a server, and the browser terminal (WebSocket). Only the stream shape leaves room for them.
- Moving existing REST endpoints (auth, sites, resources, tokens, agent panel, metric ranges) to Connect. They stay REST. They may move one at a time later, each as its own decision.
- Live streams for anything except one resource's metrics: no status, offline badge, list pages or alerts yet ("more live streams as features need them").
- HTTPS/TLS (still required before real servers; see Constraints).
- Windows agent, agent auto-update.
- A user-selectable live rate (1 s / 2 s / 5 s picker). The page only **shows** the current rate (Step 4). Can be added later if missed.

## Anti-goals (a failure even if it works)

- A revoked agent can keep sending over a stream that was opened before the revoke.
- One host can write data for another resource (still decided only by the key, never by ids the agent sends).
- The disk buffer grows without limit or noticeably loads the host (target stays < 1 % CPU, < 30 MB RAM; disk ≤ 50 MB).
- A browser tab holds more than **one** live connection to the API (browsers allow only 6 per server on plain http).
- Existing pages or the Step 3a checks stop working.
- Live 2 s samples end up in `metric_points`, or the 2 s sampler keeps running while nobody is actually looking (background tab, idle page, closed browser).
- The old agent (0.1.x) needs a **re-enroll** to move to the new version. The key and config on the host must keep working.

## Constraints

- Go 1.27 (`backend/core`, `backend/agent` are separate modules), chi router, sqlc + goose, TimescaleDB, Next 16 + React Query, TypeScript 7 (see [CLAUDE.md](../../../CLAUDE.md)).
- The owner runs all migrations (`goose up`). The builder writes them and gives the command.
- Development runs on `:5099` (`PORT=:5099`). The owner's API on `:5000` is not touched; ask them to restart it.
- No tests in the repo. Scratch tests run via `go test -overlay` from a scratch folder.
- One port only: REST, Connect (browser) and gRPC (agent) are served on the same `PORT`. On plain http that needs HTTP/1.1 **and** unencrypted HTTP/2 (h2c) on the same server (Go's `http.Server.Protocols`).
- LAN + plain http stays allowed only with the agent's `--insecure-http`, as today. TLS before real servers is unchanged.
- Install tools as they're needed and note them in [docs/BACKEND.md](../../BACKEND.md) (buf, protoc-gen-go, protoc-gen-connect-go, protoc-gen-es; npm `@bufbuild/protobuf`, `@connectrpc/connect`, `@connectrpc/connect-web`).

## Approaches considered

**Agent ↔ API**
- A. Keep HTTP POST, add the fixes. Smallest, but no server → agent path, which the planned command feature needs.
- B. WebSocket per agent. Two-way, but message types, acks, keepalive and reconnect would all be hand-built.
- **C. gRPC bidirectional stream (chosen).** Two-way, typed `.proto` messages, keepalive built in. It's also the same protocol already planned for Go ↔ Python adapters.

**Browser ↔ API**
- 2. SSE push + REST. Small, but live messages would be hand-written JSON next to the agent's `.proto`.
- **4. Connect server-streaming for live data, REST stays (chosen).** Live messages come from the same `.proto` toolchain as the agent, typed on both ends, and nothing that works today is rewritten. The owner called it "a good mid point".
- 5. Connect for every endpoint. A single style everywhere, but every page gets rewritten and retested with no speed or reliability gain for one-shot clicks.
- gRPC-Web via Envoy: not needed (Connect serves browsers directly). WebRTC: built for audio/video, wrong tool.
- Peer-to-peer (browser talks to the agent directly): rejected. The agent would have to accept incoming connections (breaks "agent opens no port"). The browser would bypass the API's cookie login, permission checks and the future audit log. Hosts behind NAT/firewalls are often unreachable from the browser, and working around that means STUN/TURN servers. It also doesn't gain speed: agent → API → browser runs over already-open connections and adds only milliseconds. (Owner asked, 2026-12-08.)

One Go library, **Connect (`connectrpc.com/connect`)**, serves both: real gRPC to the agent and the Connect protocol to the browser.

## The steps (in this order, each tested before the next)

### Step 1: No duplicate points

- New migration: a **unique index on `metric_points (resource_id, name, device, time)`**. It can replace `metric_points_series_idx` (same columns), so the table keeps one index. On a hypertable a unique index must include `time`, and this one does.
- Ingest inserts with "skip if it already exists" (`ON CONFLICT DO NOTHING`). Today's insert uses COPY (`InsertMetricPoints :copyfrom`), which can't skip conflicts. How it's replaced is left to the builder (e.g. `INSERT … SELECT unnest(…) ON CONFLICT DO NOTHING`, or COPY into a temp table then insert). The response reports how many points were new and how many were duplicates.
- The agent must resend a sample with **exactly the same timestamp** it was first sent with (true today; must stay true through the disk buffer and protobuf).
- **Late data reaches every chart (builder's call, from review):** today the 1m roll-up only re-reads the last hour and the 1h roll-up the last 3 hours, so points that arrive after a long outage (now possible: up to 24 h, Step 2) would fill the 1h chart but leave holes in 24h/7d/30d. Fix it in this step: widen the refresh windows to cover the 24 h buffer limit, or refresh the affected window after a late batch. The builder picks one and notes the cost.
- **Rollout order (shared database):** `:5000` and `:5099` use the same `nexus` database ([docs/LOCAL_INFRA.md](../../LOCAL_INFRA.md)). The new insert (`ON CONFLICT DO NOTHING`, harmless without the index) ships and the owner restarts `:5000` **first**. Only then does the owner run the migration. Otherwise a resend into the old COPY insert would fail on the new index.
- **Done when:** sending the same batch twice to `:5099` stores it once (row count unchanged, second reply says "duplicates: N"); charts unchanged; a batch timestamped 5 h ago shows up in the 24h and 7d charts too.

### Step 2: Disk buffer in the agent

- Samples are written to disk under `/var/lib/nexus-agent/` (already the agent's state dir, [config.go:15](../../../backend/agent/internal/config/config.go#L15)) **before** they are sent. They're removed only after the API confirms them.
- Limits: keep at most **24 h** of samples or **50 MB**, whichever is hit first. The oldest are dropped first and the drop is logged. (A sample is about 1 KB, so 24 h ≈ 6 MB for one host.)
- Format: **owner's preference is to be able to look inside it** while learning. Proposed: plain append-only files of one JSON line per sample (readable with `cat`, no new dependency), rotated into small segment files. The exact layout (segment size, how "sent up to here" is recorded, fsync) is left to the builder, with a short note in PHASE3 explaining it.
- A corrupted or half-written last line (power cut) is skipped with a log line, never a crash.
- **While revoked (401 / unauthenticated):** keep sampling into the buffer within the same limits. After a re-enroll onto the same resource, the buffered samples are sent. They are this host's real measurements, delivered only with its own new key, and Step G check 5 already expects "history kept". (Builder's call, from review.)
- **A batch the API rejects as invalid** (today's 400) is dropped from the buffer and logged, as today. It is never retried forever.
- Works with the current HTTP transport. Step 3 then reuses it.
- **Done when:** on the VM, stop the API, then restart the agent (and separately reboot the VM) while the API is down, then start the API → no gap in the chart. Kill the API for longer than the size/age limit in a scratch test → oldest dropped, logged, agent memory stays flat.

### Step 3: Agent ↔ API on gRPC

**Contract** (`.proto`, names indicative):
- `Enroll(EnrollRequest) → EnrollResponse`: a unary call with the same fields and the same decision tree as today's `/agent/v1/enroll` ([agent_enroll.go](../../../backend/core/internal/api/agent_enroll.go)).
- `Connect(stream AgentMessage) ↔ stream ServerMessage`: one long-lived stream per agent.
  - Agent → server: `Hello{version}`, `Batch{seq, samples}`, `Inventory{…}`.
  - Server → agent: `Ack{seq, accepted, duplicates}`, plus room for later messages (e.g. config change, commands) without breaking old agents.
  - Added in Step 4 (new message types, so an agent without them just ignores them): server → agent `SetLive{interval_seconds, ttl_seconds}` (interval 0 = stop); agent → server `LiveSample{samples}` (no `seq`, never acked, never buffered).
- The key goes in the stream's request headers (`authorization: Bearer <key>`), checked **when the stream opens** with the same lookup as today ([agent_auth.go](../../../backend/core/internal/api/agent_auth.go)). Identity comes from the key only. `resource_id` is never read from messages.

**Behaviour:**
- The agent sends a batch, waits for its `Ack`, and only then removes it from the disk buffer. After a reconnect, everything un-acked is resent (Step 1 makes that safe).
- **Revoke closes the stream at once:** the API keeps a list of open agent streams. The revoke handler closes that agent's stream, and the agent gets "unauthenticated" and behaves as today after a 401 (waits, rereads the key file, retries). As a safety net, each open stream rechecks its key about every 60 s.
- Keepalive pings (about every 20 s) so a dead connection is noticed in under a minute on both sides. `last_seen_at` keeps being updated as today, so the existing 60 s offline badge keeps working unchanged.
- Reconnect with the same backoff as today (1 s doubling to 60 s, ±20 % jitter).
- Inventory: sent on stream open and when it changes, same rules as today.
- Also close the stream when the agent's resource is soft-deleted (that invalidates the key just like a revoke).
- Served on the same port as REST: HTTP/1.1 + h2c. Nothing sits between the VM/browser and the API today (no nginx, no Next rewrite; the browser calls `NEXT_PUBLIC_API_URL` directly). A future reverse proxy must pass h2c/HTTP2 and must not buffer streams. Note that in the TLS work. The old `/agent/v1/*` REST routes are **removed** once the VM agent runs the new version (only one agent exists).
- **Upgrade path:** replace the binary (v0.2.0) and restart the service. The config and key from 0.1.x keep working, with no re-enroll. Install commands in the UI dialog and PHASE3 install guide stay the same (`enroll --url … --token … --insecure-http`, `install-service`).
- Generated code: one `.proto` source tree, Go code used by both Go modules, TS code in the frontend. Where the generated Go lives (shared module vs generated into each) is left to the builder.

**Done when:** Step G checks 1–7 pass again on the VM ([docs/PHASE3.md](../../PHASE3.md) "Done when"), plus:
- Revoke in the UI → the VM journal shows the stream closed within ~2 s, and no more points arrive.
- Pull the VM's network (or `iptables` drop) → both sides notice within ~1 min. Reconnect → no gap, no doubles.
- 0.1.1 → 0.2.0 upgrade on the VM without re-enroll.

### Step 4: Browser live stream for metrics

- `.proto` service for the browser, e.g. `WatchMetrics(resource_id) → stream Sample` (server-streaming). Served by Connect on the same port, behind the **same cookie login** as REST (`requireAuth`). CORS also allows the Connect request headers.
- Inside the API: when ingest has saved a batch, it publishes it to an **in-memory hub**. Open `WatchMetrics` streams for that resource receive it. A slow browser must never block ingest (drop to that watcher and let it resync).
- Browser: **one live connection per tab**, owned by one shared provider. The detail page asks it for its resource. Leaving the page ends the subscription.
- On (re)connect the browser reloads the current values via the existing REST calls, then applies live points. That way nothing is missed during a drop. It reconnects with backoff.
- Live points update the **1h chart and the current-value cards** on the resource detail page. The 15 s polling for those is removed while the stream is healthy. If the stream is down, polling comes back as a fallback. Other ranges (24h/7d/30d) behave as today.

**Live sampling: 2 s while watched, never stored** (owner's decision, 2026-12-08: option b, refined so idle watchers cost no rows)

The agent runs two samplers side by side:

| | Live sampler | Stored sampler |
|---|---|---|
| Runs | only while the API says someone is watching | always (as today) |
| Interval | 2 s | 15 s |
| Goes to | `LiveSample` → API in-memory hub → browser stream | disk buffer → `Batch` → `metric_points` |
| Stored in the DB | **never** | yes (raw 7 d → 1m 90 d → 1h 1 y, unchanged) |

- **Why history stays accurate:** CPU % (and network rates) are computed from counter changes since the previous sample ([metrics.go:81-89](../../../backend/agent/internal/collect/metrics.go#L81-L89)), so each stored 15 s point is the average over its 15 s, not a snapshot. A short spike is averaged into it, not lost. The live sampler keeps **its own** previous counters, so it never shifts the stored points.
- **Why not store the 2 s points:** 25 series × 30/min = 750 raw rows/min/host instead of 100. Three idle servers left open for 10 h would add ≈ 1.35 M rows for nearly flat lines, and the 1m/1h roll-up averages would barely change.
- **Who counts as watching (browser):** the resource detail page is open **on the 1h range** **and** visible (Page Visibility API: a background tab or minimised window sends Unwatch), **and** the user was active in the last 10 min. The 24h/7d/30d ranges never ask for 2 s sampling: at that zoom 2 s detail can't be seen, so it would be wasted work on the host. Switching from 1h to another range sends Unwatch; switching back sends Watch. (Owner agreed, 2026-12-09.) After 10 min without mouse/keyboard input the page shows "Live paused – click to resume" and sends Unwatch. Leaving the page, closing the tab or a dropped stream also count as Unwatch.
- **API:** counts watchers per resource. First watcher → `SetLive{2, 60}` to that resource's agent stream; it repeats the message about every 30 s while watchers remain; last watcher gone → `SetLive{0}`. Incoming `LiveSample`s go only to the hub, never to ingest. If the agent isn't connected, nothing is sent; the page shows the 15 s points as usual.
- **Agent safety net:** if no `SetLive` renewal arrives within `ttl_seconds` (60 s), or the stream drops, the live sampler stops by itself. A host can never be left sampling every 2 s by a crashed API or browser.
- **Browser chart:** live points are drawn on the 1h chart and the current-value cards like stored ones. On reload the chart shows the stored 15 s history, so the extra 2 s detail is visible only while watching. That is expected.
- **Update-rate label (read-only):** the chart header shows how often it is updating right now, so the user always knows what they're looking at. The user can't change the rate (no picker; owner's decision 2026-12-09). The label follows what is **actually arriving**, not what was asked for:
  - `● Live · every 2 s`: live samples are arriving.
  - `Updating every 15 s`: other ranges, an agent without the live sampler, or the agent not connected.
  - `Live paused – click to resume`: after 10 min idle.
  - `Reconnecting…`: the browser stream is down (polling fallback is running).
- Needs a new agent version (live sampler + `SetLive`). An agent without it keeps working at 15 s, and the page still updates live from stored batches.

- **Done when:** load on the VM (`yes > /dev/null`) shows on the 1h chart in **about 2–3 s** while the page is open; DevTools shows one stream per tab and no 15 s metric polls; **row count in `metric_points` grows at the normal 15 s rate while watching** (no 2 s rows stored); putting the tab in the background or idling 10 min → the agent journal shows the live sampler stopped within ~60 s; killing the API → the agent stops the live sampler within ~60 s by itself; stopping the API and starting it again → the page recovers by itself with no gap; logged-out request to the stream → rejected; on 24h/7d/30d the agent journal shows no live sampler; the rate label matches what is happening in each of its four states.

### Step 4b: Keep spike height in history (`cpu.max`)

The problem it fixes: a stored 15 s point is an average, so a 4 s spike to 100% on a 5% server is stored as about 30%. Once nobody is watching (or after a reload) history makes short spikes look smaller than they were. (Owner agreed, 2026-12-09.)

- The agent checks CPU every 2 s **internally**, all the time. These checks are not sent and not stored. It only keeps the highest value it sees.
- Every 15 s it sends `cpu` (the 15 s average, as today) **plus** `cpu.max` (the highest 2 s value inside those 15 s), then starts over. This is a new series name only; no schema change (the table is narrow, one row per value).
- DB effect: one extra row per 15 s per host, about +4 % raw rows. The 1m/1h roll-ups already store max per bucket, so a spike keeps its height in 7d/30d charts too.
- Chart: `cpu.max` is shown as a light line (or band) above the CPU average line. Exact look is the builder's call, following the existing chart style.
- Can feed Step 3b alerts later ("CPU max above 95 %").
- **Done when:** on the VM, a short burst (e.g. `timeout 4 yes > /dev/null`) shows near 100 % in `cpu.max` but about 30 % in `cpu` for that 15 s point. After a reload and on the 24h range the spike is still visible at full height. Raw row count grows by about 4 % compared with before.

### Later, with Step 3b alerts: store detail automatically during trouble

**Built 2026-12-19 as Step 3b Piece 4** (approach A) — [design](2026-12-19-step3b-piece4-trouble-detail.md) · [plan](../plans/2026-12-19-step3b-piece4-trouble-detail.md). While a resource has open firing/acked alerts, core sends `SetStoreDetail` on the agent stream; agent **0.5.0** stores 2 s samples via Batch (own collector). Caps: ~15 min window + rolling-hour credit (env-tunable). Live `SetLive` stays watch-only and is never stored. (Idea noted 2026-12-09; shipped with 3b alerts.)

### Step 5 onward: more live streams, each as its own small design

First candidates, in likely order: agent online/offline status (a badge within seconds instead of 60 s), the All Servers list, alerts (Step 3b). Then the browser terminal (WebSocket browser ↔ API, commands over the agent's gRPC stream).

## Left to the builder

- Exact `.proto` names and package layout. Where generated Go code lives.
- How the insert skips duplicates (unnest vs temp table).
- Disk buffer segment size, offset bookkeeping, fsync policy (within the limits above).
- Keepalive and recheck intervals within the bounds given. Hub buffer sizes.
- How the frontend's single live provider is structured, as long as it's one connection per tab and hooks keep their return shapes ([CLAUDE.md](../../../CLAUDE.md) "How a page works").

## Process

- Each step: its own plan → build → review → test on `:5099` → owner restarts `:5000` and tests on the VM → commit message (owner commits) → PHASE3 updated → next step.
- Documentation of how each piece works goes into [docs/PHASE3.md](../../PHASE3.md) ("How it works" map), so the owner can follow what was built and why.
