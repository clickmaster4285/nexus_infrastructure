# Step 3b Piece 4: Trouble 2 s detail storage — Task

**Status:** design drafted — awaiting approval  
**Goal:** While an alert is firing, store **2 s** metric samples for a short window so spikes can be replayed after reload — with a **hard cap**.

**Design:** [2026-12-19-step3b-piece4-trouble-detail.md](../specs/2026-12-19-step3b-piece4-trouble-detail.md)  
**Sketch origin:** [live-connections](../specs/2026-12-07-live-connections-design.md) § “Later, with Step 3b alerts”  
**Depends on:** Pieces 1–3b ✅

## Chosen

| Decision | v1 |
|----------|-----|
| Approach | **A** — core `SetStoreDetail` on agent stream |
| Trigger | Any firing/acknowledged alert (Critical-only later) |
| Interval | 2 s |
| Per-event | ~5 min (renew while still open) |
| Hourly cap | ≤ 15 min / resource / rolling hour |
| Series | All series (same as normal Batch) |
| Tunable | Core env vars so we can tighten later without redesign |

## Todos

- [x] **0** Owner picks A + knobs (2026-12-19)
- [ ] **1** Approve design spec
- [ ] **2** Write DIY implementation plan (small paste steps)
- [ ] **3** Implement + Done-when on TESTING SERVER
- [ ] **4** Docs (PLAN / PHASE3 / STATUS) + commit sms

## Done when

See design § Done when.
