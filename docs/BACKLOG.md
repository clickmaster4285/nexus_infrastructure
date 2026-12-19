# Backlog — fix later, one at a time

_Last updated: 2026-12-19 (alerts list not live)_

How we use this file:

1. When we find a real issue (bug, leak, rough edge), **write it here** (or point to a plan section that already lists it).
2. Do **not** fix it in the same breath unless it’s blocking the current task.
3. Later, pick **one** item, fix it as a small piece, tick it, commit.

Related lists (don’t duplicate everything — link instead):

- Phase 3 small issues: [PHASE3.md](PHASE3.md) “Small issues left on purpose”
- Step 4 final review (2 Important + 8 Minor): [step4 plan Task 7](superpowers/plans/2026-12-12-live-connections-step4-browser-live.md) — fix Important before 4b
- Frontend prototype debt: [STATUS.md](STATUS.md) “Known issues”

---

## Open

### Agent update from UI / auto-update when a new version ships

- **Wanted:** From the frontend, update the agent on **one** server or **all** enrolled servers; when a new agent version is published, agents should pull the new binary (and restart) without a manual `scp` + `systemctl restart` on each host.
- **Today:** Upgrade is manual — build on the PC, `scp` to the host, `install` to `/usr/local/bin`, restart systemd ([PHASE3.md](PHASE3.md) “Upgrade an existing agent”).
- **Rough shape (later):** core hosts versioned binaries (or a download URL); UI action “Update this agent” / “Update all”; agent receives an update command (or checks version on connect), downloads, verifies, replaces binary, restarts. Keep enroll key/config/buffer across upgrades.
- **Found:** 2026-12-19 (Piece 4 deploy — operator still hand-copies binaries to the VM).

### Alerts page does not update until manual refresh

- **Symptom:** New / resolved / ack’d alerts on Operations → Alerts only show after clicking the header refresh (or reloading the page). The green **Live** badge in the top bar does **not** mean this list is streaming.
- **Why:** `useAlerts` does a one-shot `GET /api/alerts` on mount (and on filter change / explicit `reload`). No poll interval and no push/SSE/gRPC watch for alert events. Resource charts get live metrics; the alerts table does not.
- **Wanted:** Auto-refresh while the Alerts page is open (poll every N s, or a proper alerts watch stream later) so firing/resolved rows appear without a manual refresh.
- **Found:** 2026-12-19 (Piece 4 Done-when — firing disk/RAM on TESTING SERVER invisible until refresh).

---

## Done

### Live connections Step 4 — review leftovers (summary)

- **Fixed:** 2026-12-16/17 — Important #1–#2 + Minors #3–#10. Details in entries below and [step4 plan Task 7](superpowers/plans/2026-12-12-live-connections-step4-browser-live.md).
- **Found:** 2026-12-15 final review.

### Step 4 review #10 — reconnect race (missed batch between REST and subscribe)

- **Fixed:** 2026-12-17 — after first WatchMetrics message, one-shot invalidate of 1h + latest caches.
- **Found:** 2026-12-15 final review.

### Step 4 review #9 — HTTP/1.1 ~6 connections per origin

- **Fixed:** 2026-12-17 — note in [PHASE3.md](PHASE3.md) “Rules worth remembering” (browser connection budget; HTTPS+HTTP/2 for real deploys).
- **Found:** 2026-12-15 final review.

### Step 4 review #8 — live samples skip stored time bounds

- **Fixed:** 2026-12-17 — live path uses `samplesInTimeWindow` (same as ingest); rate-limited log `live sample dropped: time outside window … fix host clock/NTP`.
- **Found:** 2026-12-15 final review.

### Step 4 review #7 — agent live edges (ticker / liveOut / late SetLive)

- **Fixed:** 2026-12-17 — renewals refresh TTL only (no ticker reset); drain `liveOut` on turn-off; ignore SetLive after session `done`; turn live off after stream close.
- **Found:** 2026-12-15 final review.

### Step 4 review #6 — stalled browser pins watch handler in stream.Send

- **Fixed:** 2026-12-16 — `sendWatch` sets a 10 s write deadline via `http.ResponseController` before each Send.
- **Found:** 2026-12-15 final review.

### Step 4 review #5 — background tab “Updating every 15 s” while not updating

- **Fixed:** 2026-12-16 — hidden tab sets `paused` (same as idle), not `updating`.
- **Found:** 2026-12-15 final review.

### Step 4 review #4 — stale “Live” label after samples stop

- **Fixed:** 2026-12-16 — 1 s timer drops status to `updating` once past `liveStatusWindowMs` (no wait for heartbeat).
- **Found:** 2026-12-15 final review.

### Step 4 review #3 — live samples fan-out to non-1h watchers

- **Fixed:** 2026-12-16 — `metricHub.publish` skips `ev.live` for watchers with `!w.live`.
- **Found:** 2026-12-15 final review.

### Step 4 review #2 — watch stream dies forever after DB blip

- **Fixed:** 2026-12-16 — session recheck returns Unavailable (not Unauthenticated) on transient DB errors; real logout still ends the stream. Frontend already reconnects on Unavailable.
- **Found:** 2026-12-15 final review.

### Step 4 review #1 — root `.env` timing overrides ignored

- **Fixed:** 2026-12-16 — `api.LoadTimings()` called from `main` after `godotenv` (removed `init()`).
- **Found:** 2026-12-15 final review.

### Auth — login shows raw database errors in the UI

- **Fixed:** 2026-12-16 — `auth.go` login lookup failure now returns `could not sign in` and logs the real error server-side only.
- **Found:** 2026-12-16 (DB container stopped → Sign In failed).
