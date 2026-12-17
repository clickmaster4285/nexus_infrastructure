# Live connections Step 4b: `cpu.max` Implementation Plan

> **For agentic workers:** Implement task-by-task. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Short CPU spikes keep their height in stored history via a new series `cpu.max` (peak of internal 2 s checks within each 15 s window), without storing 2 s rows.

**Spec:** [live-connections design § Step 4b](../specs/2026-12-07-live-connections-design.md)

**Done when:** `timeout 4 yes > /dev/null` on the VM → that 15 s interval shows ~100% on `cpu.max` and ~30% on `cpu.usage_pct`; after reload and on 24h the spike height remains; ~+1 raw row per 15 s per host.

## Files

| File | Role |
|------|------|
| `backend/agent/internal/collect/cpu_peak.go` | Always-on 2 s CPU peak tracker (in-memory only) |
| `backend/agent/internal/collect/metrics.go` | Attach `cpu.max` when emitting `cpu.usage_pct` |
| `backend/agent/internal/runner/runner.go` | Start peak ticker with the agent |
| `frontend/src/utils/metricStats.ts` | Include `cpu.max` in chart name list |
| `frontend/src/components/resources/resource-monitoring.tsx` | Draw light “CPU max” line on CPU chart |
| `docs/PHASE3.md`, `PLAN.md`, agent version | Progress + bump agent to **0.4.0** |

## Tasks

### Task 1: Agent peak tracker + `cpu.max` on 15 s samples

- [x] Add `CPUPeak` (mutex, prev times, running max); `Tick(ctx)` every ~2 s; `TakeMax() (pct float64, ok bool)` resets.
- [x] Wire into runner `sampleOnce`: append `cpu.max` when sample has `cpu.usage_pct`.
- [x] Start peak loop from `agent.Run`.
- [x] Build agent `0.4.0`.

### Task 2: Frontend chart

- [x] Add `cpu.max` to `CHART_METRICS`.
- [x] CPU chart: average + lighter muted “CPU max” series.

### Task 3: Docs + VM check

- [x] PHASE3 / PLAN: 4b notes; install version 0.4.0.
- [x] Owner: upgrade VM agent 0.4.0; burst confirmed — e.g. `cpu.max` ~50% vs `cpu.usage_pct` ~13.5% in the same 15 s (2026-12-17).
