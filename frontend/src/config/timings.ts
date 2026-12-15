/**
 * Defaults used only until GET /api/config/timings lands in React Query.
 * Real values come from the API (root .env on the core).
 */
export type AppTimings = {
  liveIntervalSeconds: number;
  liveTtlSeconds: number;
  liveRenewEverySeconds: number;
  watchHeartbeatSeconds: number;
  agentIntervalSeconds: number;
  metricsPollMs: number;
  pageIdleMs: number;
  watchStallMs: number;
  liveStatusWindowMs: number;
};

export const defaultTimings: AppTimings = {
  liveIntervalSeconds: 2,
  liveTtlSeconds: 60,
  liveRenewEverySeconds: 30,
  watchHeartbeatSeconds: 20,
  agentIntervalSeconds: 15,
  metricsPollMs: 15_000,
  pageIdleMs: 600_000,
  watchStallMs: 45_000,
  liveStatusWindowMs: 6_000,
};

export const timingsKeys = {
  all: ["config", "timings"] as const,
};
