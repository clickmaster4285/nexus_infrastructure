# Step 3b Piece 4: Trouble 2 s detail storage — Task

**Status:** implementing — DIY plan ready  
**Goal:** While an alert is firing, store **2 s** metric samples for a short window so spikes can be replayed after reload — with a **hard cap**.

**Design:** [2026-12-19-step3b-piece4-trouble-detail.md](../specs/2026-12-19-step3b-piece4-trouble-detail.md) (approved)  
**DIY plan:** [2026-12-19-step3b-piece4-trouble-detail.md](2026-12-19-step3b-piece4-trouble-detail.md)  
**Depends on:** Pieces 1–3b ✅

## Chosen

| Decision | v1 |
|----------|-----|
| Approach | **A** — core `SetStoreDetail` on agent stream |
| Trigger | Any firing/acknowledged alert (Critical-only later) |
| Interval | 2 s |
| Cap | ≤ 15 min detail / resource / rolling hour (env) |
| Series | All series via Batch |
| Tunable | Core env vars |

## Todos

- [x] **0** Owner picks A + knobs
- [x] **1** Approve design spec
- [x] **2** Write DIY implementation plan
- [ ] **3** Implement Tasks 1–6 on TESTING SERVER
- [ ] **4** Docs + commit sms
