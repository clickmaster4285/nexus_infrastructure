# Step 3b Piece 4: Trouble 2 s detail storage (design)

**Status:** built 2026-12-19 (VM Done-when pass; agent 0.5.0)  
**Approach:** **A** — core commands the agent (`SetStoreDetail` on the existing Connect stream)  
**Plan:** [2026-12-19-step3b-piece4-trouble-detail.md](../plans/2026-12-19-step3b-piece4-trouble-detail.md)  
**Date:** 2026-12-19

## Goal

When an alert is **firing**, store **2 s** metric samples for a short window so the spike can be replayed on charts after reload — without leaving a busy host writing 2 s samples all day.

## Non-goals (this piece)

- Changing live-only `SetLive` (watch 1h chart) behaviour
- Incidents / audit / notifications
- Per-mount or per-metric rule targeting beyond what the evaluator already does
- Frontend redesign (existing charts already plot whatever is in `metric_points`)

## How it works today (context)

| Path | Interval | Destination |
|------|----------|-------------|
| Stored sampler | 15 s | `Batch` → `metric_points` |
| Live sampler | 2 s while watched | `LiveSample` → browsers only, never stored |
| `cpu.max` | peak inside each 15 s | one extra stored series |

Piece 4 adds a **store-detail** mode: same sample shape as the stored path, but at 2 s, only while commanded.

## Approach A

1. Evaluator opens or keeps a **firing** alert → core sends `SetStoreDetail{interval_seconds: 2, ttl_seconds: …}` on that resource’s agent stream (same pattern as `SetLive`: renew while still needed; `interval 0` = stop).
2. Agent runs a detail sampler (own counters, like live) and pushes samples into the **disk buffer / Batch** path → they are ingested into `metric_points` (dedupe by resource+name+device+time as today).
3. Stop when: alert resolved (core sends stop), TTL expires without renewal, stream drops, or **hourly cap** reached.

Older agents ignore the unknown field and keep 15 s only (safe).

## Knob decisions (v1 for testing; env-tunable)

| Knob | v1 choice | Later |
|------|-----------|--------|
| Who triggers | **Any** open firing alert on that resource (not Critical-only) | Restrict to Critical via env/config |
| Interval | **2 s** | Same |
| Per-event window | **5 min** of detail after first open (renew while still firing; stop on resolve). Enough to see dense points in tests without huge blobs. | Raise to 10–15 min if useful |
| Hourly hard cap | **≤ 15 min** of 2 s store per resource per rolling hour. Hits early in tests if you leave rules firing; blocks “all day” growth. | Raise toward 30 min when stable |
| What to store | **All series** the stored sampler already collects (same as a normal Batch sample). Simplest; charts stay useful; no need to pass metric names on the wire. | Optional filter to breaching metric(+related) |
| Config surface | Core env vars (e.g. `TROUBLE_DETAIL_INTERVAL_SECONDS`, `TROUBLE_DETAIL_TTL_SECONDS`, `TROUBLE_DETAIL_EVENT_SECONDS`, `TROUBLE_DETAIL_MAX_SECONDS_PER_HOUR`, `TROUBLE_DETAIL_MIN_SEVERITY` empty/`any` now) | UI later if needed |

Rough row cost while detail is on: ~same series count × 30/min instead of × 4/min → about **7.5×** raw rows during the window only. Cap keeps daily growth bounded.

## Proto (sketch)

```protobuf
// Core → agent. interval_seconds 0 = stop. Agent stops if no renewal within ttl_seconds.
message SetStoreDetail {
  uint32 interval_seconds = 1;
  uint32 ttl_seconds = 2;
}

// Add to ServerMessage oneof:
//   SetStoreDetail set_store_detail = 3;
```

Detail samples use existing `Batch` (stored + acked), **not** `LiveSample`.

## Core behaviour

- When evaluator inserts/touches a **firing** alert: ensure store-detail is armed for that `resource_id` (send/renew `SetStoreDetail`).
- When the last open firing alert for that resource is gone (all resolved/silenced-as-not-open — v1: no open `firing|acknowledged` rows, or simply no `firing` — **decide in plan: treat `acknowledged` as still trouble** → yes, still renew while any non-resolved open alert exists: `firing`, `acknowledged`; stop for `resolved` / `silenced` optional — **v1: renew while status ∈ {firing, acknowledged}**).
- Track per-resource seconds of detail used in the current rolling hour; if cap exceeded, do not send renewals until the hour window allows more (log once).
- If agent not connected: no-op (same as SetLive); next connect can arm if still in trouble.

## Agent behaviour

- On `SetStoreDetail` with interval > 0: start/renew detail sampler; deadline = now + ttl.
- Each tick: sample full set → enqueue to disk buffer as normal stored samples (may coexist with 15 s sampler; times differ so no duplicate key clash).
- On interval 0, TTL expiry, or stream end: stop detail sampler.
- Live (`SetLive`) and detail are independent: watching the chart and trouble-store can both run.

## Done when

1. On TESTING SERVER, open a low-threshold firing rule → within ~1 min, `metric_points` show ~2 s spacing for that resource during the window.
2. Reload 1h chart → dense segment still visible (not live-only).
3. Resolve the alert (or wait event window) → spacing returns to ~15 s.
4. Leave alerts firing past the hourly cap → detail stops; log shows cap; 15 s continues.
5. Agent without the new field still runs at 15 s with no errors.

## Out of scope / follow-ups

- Critical-only filter, longer windows, metric subset, UI badge “capturing detail”
- Separate retention for high-res points
- Incidents linking to the dense window
