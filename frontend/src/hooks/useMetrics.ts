"use client";

import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { getLatestMetrics, getResourceMetrics } from "@/lib/agents-api";
import { CHART_METRICS, METRIC_RANGES, type MetricRange } from "@/utils/metricStats";

export const metricKeys = {
  all: ["metrics"] as const,
  ranges: (resourceId: string) => [...metricKeys.all, "range", resourceId] as const,
  range: (resourceId: string, range: MetricRange) => [...metricKeys.all, "range", resourceId, range] as const,
  latest: (resourceId: string) => [...metricKeys.all, "latest", resourceId] as const,
};

export function useResourceMetrics(
  resourceId: string,
  range: MetricRange,
  options: { enabled?: boolean; streaming?: boolean } = {},
) {
  const streaming = options.streaming ?? false;
  return useQuery({
    queryKey: metricKeys.range(resourceId, range),
    queryFn: () => {
      const to = Date.now();
      return getResourceMetrics(resourceId, {
        names: CHART_METRICS,
        from: new Date(to - METRIC_RANGES[range]).toISOString(),
        to: new Date(to).toISOString(),
      });
    },
    enabled: Boolean(resourceId) && (options.enabled ?? true),
    // Stream fills the cache; poll only as fallback when the stream is not healthy.
    refetchInterval: streaming ? false : range === "1h" ? 15_000 : false,
    placeholderData: keepPreviousData,
  });
}

export function useLatestMetrics(
  resourceId: string,
  options: { enabled?: boolean; streaming?: boolean } = {},
) {
  const streaming = options.streaming ?? false;
  return useQuery({
    queryKey: metricKeys.latest(resourceId),
    queryFn: () => getLatestMetrics(resourceId),
    enabled: Boolean(resourceId) && (options.enabled ?? true),
    refetchInterval: streaming ? false : 15_000,
  });
}
