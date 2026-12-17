"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useQueryClient } from "@tanstack/react-query";
import type { WatchMetricsResponse } from "@/gen/nexus/metrics/v1/metrics_pb";
import { metricKeys } from "@/hooks/useMetrics";
import { usePageActivity } from "@/hooks/usePageActivity";
import type { LatestMetric, MetricsResponse } from "@/lib/agents-api";
import { useTimings } from "@/hooks/useTimings";
import { metricsClient } from "@/lib/metrics-stream";
import {
  METRIC_RANGES,
  mergeLiveIntoLatest,
  mergeLiveIntoRange,
  type LiveSampleIn,
} from "@/utils/metricStats";

export type LiveStatus = "live" | "updating" | "paused" | "reconnecting" | "off";

type Registration = {
  id: number;
  resourceId: string;
  enabled: boolean;
  live: boolean;
  setStatus: (s: LiveStatus) => void;
};

type LiveMetricsContextValue = {
  register: (r: Omit<Registration, "id">) => () => void;
  resume: () => void;
};

const LiveMetricsContext = createContext<LiveMetricsContextValue | null>(null);

function toLiveSamples(msg: WatchMetricsResponse): LiveSampleIn[] {
  return msg.samples.map((s) => ({
    timeMs: Number(s.timeMs),
    values: s.values.map((v) => ({
      name: v.name,
      device: v.device,
      value: v.value,
    })),
  }));
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("aborted", "AbortError"));
      return;
    }
    const t = setTimeout(() => resolve(), ms);
    const onAbort = () => {
      clearTimeout(t);
      reject(new DOMException("aborted", "AbortError"));
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

function isAbortError(err: unknown): boolean {
  if (err instanceof DOMException && err.name === "AbortError") return true;
  if (err instanceof ConnectError && err.code === Code.Canceled) return true;
  return false;
}

/**
 * Owns the single WatchMetrics stream for the tab and merges samples into
 * the React Query 1h + latest caches. Newest useLiveMetrics caller wins.
 */
export function LiveMetricsProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const timings = useTimings();
  const { visible, idle, resume } = usePageActivity(timings.pageIdleMs);
  const nextId = useRef(0);
  const [active, setActive] = useState<Registration | null>(null);
  const activeRef = useRef<Registration | null>(null);
  activeRef.current = active;

  const register = useCallback((r: Omit<Registration, "id">) => {
    const id = ++nextId.current;
    const entry: Registration = { ...r, id };
    setActive(entry);
    return () => {
      setActive((cur) => (cur?.id === id ? null : cur));
    };
  }, []);

  // Push paused / off when the stream loop is not running.
  useEffect(() => {
    const reg = active;
    if (!reg) return;
    if (!reg.enabled) {
      reg.setStatus("off");
      return;
    }
    // Idle or background: stream stopped (Unwatch). "paused" matches Done-when
    // and does not claim "Updating every 15 s" while the live stream is down.
    // (paused → poll may still run as fallback; live 2 s sampling does not.)
    if (idle || !visible) {
      reg.setStatus("paused");
    }
  }, [active, idle, visible]);

  useEffect(() => {
    const reg = active;
    if (!reg?.enabled || !reg.resourceId || idle || !visible) {
      return;
    }

    const resourceId = reg.resourceId;
    const live = reg.live;
    let cancelled = false;
    let backoffMs = 1000;
    let attempt = new AbortController();

    const setStatus = (s: LiveStatus) => {
      activeRef.current?.setStatus(s);
    };

    const mergeMessage = (msg: WatchMetricsResponse) => {
      if (msg.samples.length === 0) return; // heartbeat
      const samples = toLiveSamples(msg);
      const now = Date.now();
      queryClient.setQueryData<MetricsResponse>(metricKeys.range(resourceId, "1h"), (old) =>
        old ? mergeLiveIntoRange(old, samples, now, METRIC_RANGES["1h"]) : old,
      );
      // Spec: live updates chart + current-value cards (latest). Only touch 1h range key.
      queryClient.setQueryData<LatestMetric[]>(metricKeys.latest(resourceId), (old) =>
        mergeLiveIntoLatest(old ?? [], samples),
      );
    };

    const run = async () => {
      while (!cancelled) {
        attempt = new AbortController();
        setStatus("reconnecting");
        try {
          await queryClient.invalidateQueries({ queryKey: metricKeys.range(resourceId, "1h") });
          await queryClient.invalidateQueries({ queryKey: metricKeys.latest(resourceId) });
          if (cancelled) return;

          let lastMsgAt = Date.now();
          let lastLiveAt = 0;
          const stall = setInterval(() => {
            if (Date.now() - lastMsgAt > timings.watchStallMs) {
              attempt.abort();
            }
          }, 5_000);
          // Don't wait for the next heartbeat (~20 s) to drop "Live" after samples stop.
          const liveWatch = setInterval(() => {
            if (lastLiveAt > 0 && Date.now() - lastLiveAt >= timings.liveStatusWindowMs) {
              setStatus("updating");
            }
          }, 1_000);

          try {
            const stream = metricsClient.watchMetrics(
              { resourceId, live },
              { signal: attempt.signal },
            );
            setStatus(
              lastLiveAt > 0 && Date.now() - lastLiveAt < timings.liveStatusWindowMs
                ? "live"
                : "updating",
            );

            // After we're on the stream, re-fetch once so a stored batch that
            // landed between the pre-stream REST snapshot and subscribe is not missed
            // (poll is off while streaming).
            let resynced = false;
            for await (const msg of stream) {
              if (cancelled) break;
              lastMsgAt = Date.now();
              backoffMs = 1000;
              if (msg.live && msg.samples.length > 0) {
                lastLiveAt = Date.now();
              }
              mergeMessage(msg);
              setStatus(
                lastLiveAt > 0 && Date.now() - lastLiveAt < timings.liveStatusWindowMs
                  ? "live"
                  : "updating",
              );
              if (!resynced) {
                resynced = true;
                void queryClient.invalidateQueries({ queryKey: metricKeys.range(resourceId, "1h") });
                void queryClient.invalidateQueries({ queryKey: metricKeys.latest(resourceId) });
              }
            }
          } finally {
            clearInterval(stall);
            clearInterval(liveWatch);
          }

          if (cancelled) return;
          // Clean end → reconnect with backoff.
        } catch (err) {
          if (cancelled || isAbortError(err)) {
            if (cancelled) return;
            // Stall abort or intentional restart → reconnect soon.
            backoffMs = Math.min(backoffMs, 1000);
          } else if (err instanceof ConnectError) {
            if (err.code === Code.Unauthenticated) {
              setStatus("off");
              return;
            }
            if (err.code === Code.ResourceExhausted) {
              backoffMs = 0; // reconnect at once
            } else {
              backoffMs = Math.min(Math.max(backoffMs, 1000) * 2, 30_000);
            }
          } else {
            backoffMs = Math.min(Math.max(backoffMs, 1000) * 2, 30_000);
          }
        }

        if (cancelled) return;
        setStatus("reconnecting");
        try {
          if (backoffMs > 0) await sleep(backoffMs, attempt.signal);
        } catch {
          if (cancelled) return;
        }
        if (backoffMs === 0) backoffMs = 1000;
        else if (backoffMs < 30_000) {
          // next failure doubles; leave as-is until error path updates
        }
      }
    };

    void run();

    return () => {
      cancelled = true;
      attempt.abort();
    };
  }, [active, idle, visible, queryClient, timings.watchStallMs, timings.liveStatusWindowMs]);

  // Stable identity — a new object each render would re-fire useLiveMetrics'
  // effect (cleanup setActive + register setActive) in an infinite loop.
  const value = useMemo<LiveMetricsContextValue>(
    () => ({ register, resume }),
    [register, resume],
  );

  return (
    <LiveMetricsContext.Provider value={value}>{children}</LiveMetricsContext.Provider>
  );
}

/**
 * Subscribe this resource to the tab's single WatchMetrics stream.
 * A newer caller replaces any previous one.
 */
export function useLiveMetrics(
  resourceId: string,
  opts: { enabled: boolean; live: boolean },
): { status: LiveStatus; resume: () => void } {
  const ctx = useContext(LiveMetricsContext);
  if (!ctx) {
    throw new Error("useLiveMetrics must be used within LiveMetricsProvider");
  }
  const { register, resume } = ctx;
  const [status, setStatus] = useState<LiveStatus>("off");

  useEffect(() => {
    return register({
      resourceId,
      enabled: opts.enabled,
      live: opts.live,
      setStatus,
    });
  }, [register, resourceId, opts.enabled, opts.live]);

  return { status, resume };
}
