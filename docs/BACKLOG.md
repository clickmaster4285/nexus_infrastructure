# Backlog — fix later, one at a time

_Last updated: 2026-12-17 (minor #9 HTTP/1.1 conn note)_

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

### Live connections Step 4 — review leftovers

- **Found:** 2026-12-15 final review.
- **What:** Full numbered list lives in the [step4 plan](superpowers/plans/2026-12-12-live-connections-step4-browser-live.md) (Task 7 Step 2).
  - **Important (before 4b):** ~~(1) timings `.env` load~~ ✅; ~~(2) watch stream vs DB blip~~ ✅ fixed 2026-12-16.
  - **Minor:** ~~live fan-out~~ ✅; ~~stale Live label~~ ✅; ~~background label~~ ✅; ~~slow Send pin~~ ✅; ~~agent live edges~~ ✅; ~~live time bounds~~ ✅; ~~HTTP/1.1 conn note~~ ✅; reconnect race.
- **Status:** open — remaining Minors one at a time, then 4b.

---

## Done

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
