"use client";

import { useMemo, useState } from "react";
import { Activity } from "lucide-react";
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";

import { Panel } from "@/components/shared/panel";
import { useLiveMetrics, type LiveStatus } from "@/components/providers/live-metrics-provider";
import { useLatestMetrics, useResourceMetrics } from "@/hooks/useMetrics";
import { getApiErrorMessage } from "@/lib/api";
import type { LatestMetric, MetricSeries } from "@/lib/agents-api";
import type { Resource } from "@/lib/resources-api";
import { lastSeenLabel } from "@/utils/resourceStats";
import { useTimings } from "@/hooks/useTimings";
import {
  CHART_METRICS,
  METRIC_RANGES,
  formatBps,
  formatPct,
  seriesKey,
  toChartRows,
  type MetricRange,
} from "@/utils/metricStats";

function UpdateRateLabel({
  status,
  onResume,
  liveIntervalSeconds,
  metricsPollMs,
}: {
  status: LiveStatus;
  onResume: () => void;
  liveIntervalSeconds: number;
  metricsPollMs: number;
}) {
  if (status === "off") return null;
  if (status === "paused") {
    return (
      <button
        type="button"
        onClick={onResume}
        className="text-[0.75rem] text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
      >
        Live paused – click to resume
      </button>
    );
  }
  if (status === "live") {
    return (
      <span className="text-[0.75rem] text-muted-foreground" role="status">
        ● Live · every {liveIntervalSeconds} s
      </span>
    );
  }
  // updating | reconnecting — stored / poll fallback wording
  const pollSec = Math.round(metricsPollMs / 1000);
  return (
    <span className="text-[0.75rem] text-muted-foreground" role="status">
      Updating every {pollSec} s
    </span>
  );
}

const COLORS = [
  "oklch(0.6011 0.1918 257.94)",
  "oklch(0.6907 0.1499 159.66)",
  "oklch(0.5973 0.2487 303.19)",
  "oklch(0.7686 0.1647 70.08)",
  "oklch(0.6219 0.2045 21.23)",
];

const TOOLTIP_STYLE = { border: "0.0625rem solid var(--border)", borderRadius: 8, fontSize: 12, background: "var(--popover)" } as const;
const TICK = { fill: "var(--muted-foreground)", fontSize: 11 } as const;

const timeFormat = new Intl.DateTimeFormat("en", { hour: "2-digit", minute: "2-digit", hour12: false });
const dayFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric" });
const fullFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });

function StatTile({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <div className="min-w-0 rounded-lg border border-border bg-card px-3 py-2.5">
      <div className="text-[0.6875rem] text-muted-foreground">{label}</div>
      <div className="mt-0.5 truncate text-[1.125rem] font-semibold tabular-nums text-foreground">{value}</div>
      <div className="truncate text-[0.6875rem] text-muted-foreground">{sub || " "}</div>
    </div>
  );
}

type Line = { key: string; label: string; muted?: boolean };

function linesFor(series: MetricSeries[], name: string, labelOf: (s: MetricSeries) => string, muted?: boolean): Line[] {
  return series.filter((s) => s.name === name).map((s) => ({ key: seriesKey(s.name, s.device), label: labelOf(s), muted }));
}

function MetricChart({
  title, rows, lines, range, yFormat, domain,
}: {
  title: string;
  rows: Array<{ t: number } & Record<string, number>>;
  lines: Line[];
  range: MetricRange;
  yFormat: (n: number) => string;
  domain?: [number, number];
}) {
  const xFormat = (t: number) => (range === "1h" || range === "24h" ? timeFormat : dayFormat).format(new Date(t));
  const gradientPrefix = title.replace(/\W/g, "");
  return (
    <Panel title={title} className="min-w-0 p-4" showOptions={false}
      action={lines.length > 1 ? (
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-[0.6875rem] text-muted-foreground">
          {lines.map((line, i) => <span key={line.key} className="inline-flex items-center gap-1.5"><i className="h-2 w-2 rounded-full" style={{ backgroundColor: COLORS[i % COLORS.length] }} />{line.label}</span>)}
        </div>
      ) : undefined}>
      <div className="h-[12rem] min-w-0">
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart data={rows} margin={{ top: 10, right: 12, left: 0, bottom: 0 }}>
            <defs>
              {lines.map((line, i) => (
                <linearGradient key={line.key} id={`${gradientPrefix}-${i}`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={COLORS[i % COLORS.length]} stopOpacity={line.muted ? 0.06 : 0.2} />
                  <stop offset="100%" stopColor={COLORS[i % COLORS.length]} stopOpacity={line.muted ? 0 : 0.015} />
                </linearGradient>
              ))}
            </defs>
            <CartesianGrid stroke="var(--border)" strokeDasharray="3 5" vertical={false} />
            <XAxis dataKey="t" type="number" scale="time" domain={["dataMin", "dataMax"]} tickFormatter={xFormat} tickMargin={8} minTickGap={40} tick={TICK} axisLine={{ stroke: "var(--border)" }} tickLine={false} />
            <YAxis domain={domain ?? [0, "auto"]} tickFormatter={yFormat} width={56} tick={TICK} axisLine={false} tickLine={false} />
            <Tooltip
              contentStyle={TOOLTIP_STYLE}
              labelFormatter={(t) => fullFormat.format(new Date(Number(t)))}
              formatter={(value) => (typeof value === "number" ? yFormat(value) : String(value ?? "—"))}
            />
            {lines.map((line, i) => (
              <Area
                key={line.key}
                type="monotone"
                dataKey={(row: Record<string, number>) => row[line.key]}
                name={line.label}
                stroke={line.muted ? "var(--muted-foreground)" : COLORS[i % COLORS.length]}
                strokeWidth={line.muted ? 1.5 : 2}
                strokeOpacity={line.muted ? 0.85 : 1}
                fill={line.muted ? "none" : `url(#${gradientPrefix}-${i})`}
                connectNulls
                isAnimationActive={false}
                activeDot={line.muted ? false : { r: 4, strokeWidth: 2, stroke: "var(--card)" }}
              />
            ))}
          </AreaChart>
        </ResponsiveContainer>
      </div>
    </Panel>
  );
}

function latestStats(latest: LatestMetric[] | undefined) {
  const all = latest ?? [];
  const one = (name: string) => all.find((m) => m.name === name)?.value;
  const sum = (name: string) => {
    const rows = all.filter((m) => m.name === name);
    return rows.length ? rows.reduce((acc, m) => acc + m.value, 0) : undefined;
  };
  const disks = all.filter((m) => m.name === "disk.used_pct");
  const fullest = disks.length ? disks.reduce((a, b) => (b.value > a.value ? b : a)) : undefined;
  return { cpu: one("cpu.usage_pct"), mem: one("mem.used_pct"), fullest, rx: sum("net.rx_bps"), tx: sum("net.tx_bps") };
}

export function ResourceMonitoring({ resource }: { resource: Resource }) {
  const isAgent = resource.source === "agent";
  const [range, setRange] = useState<MetricRange>("1h");
  const timings = useTimings();
  // Provider also respects visibility / idle; live sampling only on 1h.
  const { status: liveStatus, resume } = useLiveMetrics(resource.id, {
    enabled: isAgent,
    live: range === "1h",
  });
  const streaming = liveStatus === "live" || liveStatus === "updating";
  const metrics = useResourceMetrics(resource.id, range, { enabled: isAgent, streaming });
  const latest = useLatestMetrics(resource.id, { enabled: isAgent, streaming });

  // While placeholder data is shown the series belongs to the previously selected range.
  const [dataRange, setDataRange] = useState<MetricRange>(range);
  const stale = metrics.isPlaceholderData;
  if (!stale && metrics.data && dataRange !== range) setDataRange(range);
  const axisRange = stale ? dataRange : range;
  const series = useMemo(() => metrics.data?.series ?? [], [metrics.data]);
  const rows = useMemo(() => toChartRows(series, CHART_METRICS), [series]);
  const stats = latestStats(latest.data);

  if (!isAgent) {
    return (
      <Panel title="Monitoring" className="min-w-0 p-4" showOptions={false}>
        <div className="flex items-start gap-3 py-2 text-[0.75rem] text-muted-foreground">
          <Activity size={18} className="mt-0.5 shrink-0 text-primary" aria-hidden="true" />
          <p>
            {resource.kind === "server"
              ? "CPU, memory, disk, network and uptime charts appear here once the monitoring agent is installed on this server."
              : "Latency, uptime and interface health appear here once the site collector polls this device."}
            {resource.lastSeenAt && ` Last report ${lastSeenLabel(resource.lastSeenAt, Date.now())}.`}
          </p>
        </div>
      </Panel>
    );
  }

  const headerAction = (
    <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1">
      <UpdateRateLabel
        status={liveStatus}
        onResume={resume}
        liveIntervalSeconds={timings.liveIntervalSeconds}
        metricsPollMs={timings.metricsPollMs}
      />
      <div role="tablist" aria-label="Time range" className="flex gap-1">
        {(Object.keys(METRIC_RANGES) as MetricRange[]).map((value) => (
          <button
            key={value}
            type="button"
            role="tab"
            aria-selected={range === value}
            onClick={() => setRange(value)}
            className={`rounded-md px-2.5 py-1.5 text-[0.75rem] font-medium transition-colors ${range === value ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground"}`}
          >{value}</button>
        ))}
      </div>
    </div>
  );

  const pct = (v: number | undefined) => (v === undefined ? "—" : formatPct(v));
  const bps = (v: number | undefined) => (v === undefined ? "—" : formatBps(v));

  return (
    <section aria-label="Monitoring" className="flex min-w-0 flex-col gap-3">
      <Panel title="Monitoring" className="min-w-0 p-4" showOptions={false} action={headerAction}>
        <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
          <StatTile label="CPU" value={pct(stats.cpu)} />
          <StatTile label="Memory" value={pct(stats.mem)} />
          <StatTile label="Disk (fullest)" value={pct(stats.fullest?.value)} sub={stats.fullest?.device} />
          <StatTile label="Net in" value={bps(stats.rx)} />
          <StatTile label="Net out" value={bps(stats.tx)} />
        </div>
      </Panel>

      {metrics.isPending ? (
        <p className="py-3 text-[0.75rem] text-muted-foreground">Loading metrics…</p>
      ) : !metrics.data ? (
        <p className="py-3 text-[0.75rem] text-rose-600">{getApiErrorMessage(metrics.error, "Could not load metrics")}</p>
      ) : series.length === 0 ? (
        <p className="rounded-lg border border-border bg-card py-6 text-center text-[0.75rem] text-muted-foreground">Waiting for the first report from the agent…</p>
      ) : (
        <>
          {stale && <p role="status" className="text-[0.75rem] text-muted-foreground">Loading {range}…</p>}
          {metrics.isError && !stale && <p className="text-[0.75rem] text-rose-600">{getApiErrorMessage(metrics.error, "Could not refresh metrics")}</p>}
          <div className={`grid min-w-0 gap-3 transition-opacity xl:grid-cols-2 ${stale ? "opacity-50" : ""}`}>
            <MetricChart
              title="CPU Usage"
              rows={rows}
              range={axisRange}
              yFormat={formatPct}
              domain={[0, 100]}
              lines={[
                ...linesFor(series, "cpu.usage_pct", () => "CPU"),
                ...linesFor(series, "cpu.max", () => "CPU max", true),
              ]}
            />
            <MetricChart title="Memory Usage" rows={rows} range={axisRange} yFormat={formatPct} domain={[0, 100]} lines={linesFor(series, "mem.used_pct", () => "Memory")} />
            <MetricChart title="Network" rows={rows} range={axisRange} yFormat={formatBps} lines={[...linesFor(series, "net.rx_bps", (s) => (s.device ? `In ${s.device}` : "In")), ...linesFor(series, "net.tx_bps", (s) => (s.device ? `Out ${s.device}` : "Out"))]} />
            <MetricChart title="Disk Usage" rows={rows} range={axisRange} yFormat={formatPct} domain={[0, 100]} lines={linesFor(series, "disk.used_pct", (s) => s.device || "disk")} />
          </div>
        </>
      )}
    </section>
  );
}
