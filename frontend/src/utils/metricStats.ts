import type { LatestMetric, MetricsResponse, MetricSeries } from "@/lib/agents-api";
import type { Resource } from "@/lib/resources-api";

export const METRIC_RANGES = { "1h": 3_600_000, "24h": 86_400_000, "7d": 604_800_000, "30d": 2_592_000_000 } as const;
export type MetricRange = keyof typeof METRIC_RANGES;

export const CHART_METRICS = ["cpu.usage_pct", "cpu.max", "mem.used_pct", "net.rx_bps", "net.tx_bps", "disk.used_pct"];

/** Agent counts as offline after this long without a report. */
export const AGENT_OFFLINE_AFTER_MS = 60_000;

/** One live or stored sample from the WatchMetrics stream (before chart merge). */
export type LiveSampleIn = {
  timeMs: number;
  values: { name: string; device: string; value: number }[];
};

/** Series key: `name`, or `name|device` when the series has a device. */
export function seriesKey(name: string, device: string): string {
  return device ? `${name}|${device}` : name;
}

/**
 * Fold stream samples into a range chart cache (used for the 1h window).
 * Same timestamp replaces; points older than `now - windowMs` are dropped.
 */
export function mergeLiveIntoRange(
  data: MetricsResponse,
  samples: LiveSampleIn[],
  now: number,
  windowMs: number,
): MetricsResponse {
  if (samples.length === 0) return data;

  const cutoff = now - windowMs;
  const byKey = new Map<string, MetricSeries>();
  for (const s of data.series) {
    byKey.set(seriesKey(s.name, s.device), {
      name: s.name,
      device: s.device,
      points: s.points.map(([iso, v]) => [iso, v] as [string, number]),
    });
  }

  for (const sample of samples) {
    if (sample.timeMs < cutoff) continue;
    const iso = new Date(sample.timeMs).toISOString();
    for (const v of sample.values) {
      const key = seriesKey(v.name, v.device);
      let series = byKey.get(key);
      if (!series) {
        series = { name: v.name, device: v.device, points: [] };
        byKey.set(key, series);
      }
      const points = series.points;
      const last = points.length > 0 ? points[points.length - 1] : undefined;
      if (last && last[0] === iso) {
        last[1] = v.value;
        continue;
      }
      // Insert sorted (stream is usually append-only; binary-ish scan from end).
      let i = points.length;
      while (i > 0 && points[i - 1][0] > iso) i--;
      if (i > 0 && points[i - 1][0] === iso) {
        points[i - 1][1] = v.value;
      } else {
        points.splice(i, 0, [iso, v.value]);
      }
    }
  }

  const series: MetricSeries[] = [];
  for (const s of byKey.values()) {
    s.points = s.points.filter(([iso]) => new Date(iso).getTime() >= cutoff);
    series.push(s);
  }
  return { ...data, series };
}

/** Fold stream samples into the latest-value cards; newest time wins per name+device. */
export function mergeLiveIntoLatest(latest: LatestMetric[], samples: LiveSampleIn[]): LatestMetric[] {
  if (samples.length === 0) return latest;

  const byKey = new Map<string, LatestMetric>();
  for (const m of latest) {
    byKey.set(seriesKey(m.name, m.device), { ...m });
  }
  for (const sample of samples) {
    const iso = new Date(sample.timeMs).toISOString();
    for (const v of sample.values) {
      const key = seriesKey(v.name, v.device);
      const prev = byKey.get(key);
      if (prev && new Date(prev.time).getTime() > sample.timeMs) continue;
      byKey.set(key, { name: v.name, device: v.device, value: v.value, time: iso });
    }
  }
  return [...byKey.values()];
}

/** Join series on timestamp into rows for Recharts, keyed by `seriesKey`. Only `names` are kept. */
export function toChartRows(series: MetricSeries[], names: string[]): Array<{ t: number } & Record<string, number>> {
  const wanted = new Set(names);
  const rows = new Map<number, { t: number } & Record<string, number>>();
  for (const s of series) {
    if (!wanted.has(s.name)) continue;
    const key = seriesKey(s.name, s.device);
    for (const [iso, value] of s.points) {
      const t = new Date(iso).getTime();
      let row = rows.get(t);
      if (!row) {
        row = { t } as { t: number } & Record<string, number>;
        rows.set(t, row);
      }
      row[key] = value;
    }
  }
  return [...rows.values()].sort((a, b) => a.t - b.t);
}

export function formatBytes(n: number): string {
  if (!Number.isFinite(n)) return "—";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let value = Math.abs(n);
  let i = 0;
  while (value >= 1024 && i < units.length - 1) { value /= 1024; i++; }
  return `${n < 0 ? "-" : ""}${value >= 100 || i === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[i]}`;
}

/** Bits per second, decimal units. */
export function formatBps(n: number): string {
  if (!Number.isFinite(n)) return "—";
  const units = ["bps", "Kbps", "Mbps", "Gbps", "Tbps"];
  let value = Math.abs(n);
  let i = 0;
  while (value >= 1000 && i < units.length - 1) { value /= 1000; i++; }
  return `${n < 0 ? "-" : ""}${value >= 100 || i === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[i]}`;
}

export function formatPct(n: number): string {
  return Number.isFinite(n) ? `${n.toFixed(n >= 100 ? 0 : 1)}%` : "—";
}

export function isAgentOffline(resource: Resource, now: number): boolean {
  if (resource.source !== "agent") return false;
  if (!resource.lastSeenAt) return true;
  return now - new Date(resource.lastSeenAt).getTime() > AGENT_OFFLINE_AFTER_MS;
}
