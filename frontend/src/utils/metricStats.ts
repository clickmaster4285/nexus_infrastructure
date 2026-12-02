import type { MetricSeries } from "@/lib/agents-api";
import type { Resource } from "@/lib/resources-api";

export const METRIC_RANGES = { "1h": 3_600_000, "24h": 86_400_000, "7d": 604_800_000, "30d": 2_592_000_000 } as const;
export type MetricRange = keyof typeof METRIC_RANGES;

export const CHART_METRICS = ["cpu.usage_pct", "mem.used_pct", "net.rx_bps", "net.tx_bps", "disk.used_pct"];

/** Agent counts as offline after this long without a report. */
export const AGENT_OFFLINE_AFTER_MS = 60_000;

/** Series key: `name`, or `name|device` when the series has a device. */
export function seriesKey(name: string, device: string): string {
  return device ? `${name}|${device}` : name;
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
