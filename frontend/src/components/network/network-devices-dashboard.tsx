"use client";

import { useMemo, useState, type ReactNode } from "react";
import dynamic from "next/dynamic";
import { Download, Plus, RefreshCw, Search } from "lucide-react";

import { PageHeader } from "@/components/layout/page-header";
import { ResourceFormDialog } from "@/components/resources/resource-form-dialog";
import { ResourcesTable } from "@/components/resources/resources-table";
import { MetricCard } from "@/components/shared/metric-card";
import { Panel } from "@/components/shared/panel";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useResources } from "@/hooks/useResources";
import { useSites } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import { RESOURCE_STATUSES, type Resource } from "@/lib/resources-api";
import type { Site } from "@/lib/sites-api";
import type { MetricStat } from "@/mocks/dashboard";
import {
  RESOURCE_SOURCE_LABEL,
  RESOURCE_STATUS_LABEL,
  countResourcesBy,
  countResourcesBySite,
  resourceDetail,
  resourceMatches,
} from "@/utils/resourceStats";
import { percentOf, siteToMapSite } from "@/utils/siteStats";

const NocOsmMap = dynamic(
  () => import("@/components/live-operations/noc-osm-map").then((module) => module.NocOsmMap),
  { ssr: false, loading: () => <div className="grid h-full min-h-[12rem] place-items-center rounded-md bg-card text-[0.75rem] text-muted-foreground">Loading map…</div> },
);

const ALL = "all";
const UNKNOWN_TYPE = "Unknown";
const BAR_COLORS = ["oklch(0.6311 0.1762 253.47)", "oklch(0.7035 0.1467 162.06)", "oklch(0.6136 0.2015 304.89)", "oklch(0.7773 0.1563 71.03)", "oklch(0.706 0.0425 255.35)"];

const deviceType = (device: Resource) => resourceDetail(device) || UNKNOWN_TYPE;

/** label → count, largest first. */
function tally(values: string[]): Array<{ name: string; count: number }> {
  const counts = new Map<string, number>();
  for (const value of values) counts.set(value, (counts.get(value) ?? 0) + 1);
  return [...counts].map(([name, count]) => ({ name, count })).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
}

function CountBars({ rows, total }: { rows: Array<{ name: string; count: number }>; total: number }) {
  return (
    <div className="space-y-3 pt-2">
      {rows.map((row, index) => (
        <div key={row.name} className="grid grid-cols-[6.5rem_minmax(0,1fr)_2rem] items-center gap-2 text-[0.75rem]">
          <span className="truncate font-medium text-foreground">{row.name}</span>
          <div className="h-2 rounded-full bg-muted"><div className="h-full rounded-full" style={{ width: `${total ? (row.count / total) * 100 : 0}%`, background: BAR_COLORS[index % BAR_COLORS.length] }} /></div>
          <b className="text-right tabular-nums text-foreground">{row.count}</b>
        </div>
      ))}
    </div>
  );
}

function Message({ children }: { children: ReactNode }) {
  return <div className="grid min-h-[9rem] flex-1 place-items-center px-4 text-center text-[0.75rem] text-muted-foreground">{children}</div>;
}

function downloadCsv(filename: string, rows: string[][]) {
  const csv = rows.map((row) => row.map((value) => `"${String(value).replaceAll('"', '""')}"`).join(",")).join("\n");
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
  link.download = filename;
  link.click();
  URL.revokeObjectURL(link.href);
}

export function NetworkDevicesDashboard() {
  const devicesQuery = useResources({ kind: "network" });
  const sitesQuery = useSites();
  const devices = useMemo(() => devicesQuery.data ?? [], [devicesQuery.data]);
  const sitesById = useMemo(() => new Map((sitesQuery.data ?? []).map((site) => [site.id, site])), [sitesQuery.data]);

  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<string>(ALL);
  const [type, setType] = useState<string>(ALL);
  const [siteId, setSiteId] = useState<string>(ALL);
  const [addOpen, setAddOpen] = useState(false);

  const counts = useMemo(() => countResourcesBy(devices, "status"), [devices]);
  const types = useMemo(() => tally(devices.map(deviceType)), [devices]);
  const vendors = useMemo(() => tally(devices.map((device) => device.vendor || "Unknown")), [devices]);
  const perSite = useMemo(() => countResourcesBySite(devices), [devices]);
  const deviceSites = useMemo(
    () => [...perSite.keys()].map((id) => sitesById.get(id)).filter((site): site is Site => Boolean(site)).sort((a, b) => a.code.localeCompare(b.code)),
    [perSite, sitesById],
  );
  const mapSites = useMemo(() => deviceSites.map(siteToMapSite), [deviceSites]);

  const filtered = useMemo(
    () => devices.filter((device) =>
      resourceMatches(device, search)
      && (status === ALL || device.status === status)
      && (type === ALL || deviceType(device) === type)
      && (siteId === ALL || device.siteId === siteId)),
    [devices, search, status, type, siteId],
  );

  const total = devices.length;
  const value = (n: number | undefined) => (devicesQuery.isPending ? "—" : `${n ?? 0}`);
  const stats: MetricStat[] = [
    { label: "Total Devices", value: value(total), change: `Across ${deviceSites.length} ${deviceSites.length === 1 ? "site" : "sites"}`, trend: "flat", tone: "blue", icon: "router" },
    { label: "Online", value: value(counts.online), change: `${percentOf(counts.online ?? 0, total)} of total`, trend: "flat", tone: "green", icon: "online" },
    { label: "Degraded", value: value(counts.degraded), change: `${percentOf(counts.degraded ?? 0, total)} of total`, trend: "flat", tone: "amber", icon: "warning" },
    { label: "Offline", value: value(counts.offline), change: `${percentOf(counts.offline ?? 0, total)} of total`, trend: "flat", tone: "red", icon: "offline" },
    { label: "Pending Approval", value: value(counts.pending), change: "Discovered, not approved", trend: "flat", tone: "purple", icon: "network" },
  ];

  const refreshing = devicesQuery.isFetching || sitesQuery.isFetching;
  const refresh = () => { void devicesQuery.refetch(); void sitesQuery.refetch(); };
  const exportCsv = () => downloadCsv("nexus-network-devices.csv", [
    ["Device", "Type", "Site", "IP", "Public IP", "Vendor", "Model", "Environment", "Status", "Source", "Last Seen"],
    ...filtered.map((device) => {
      const site = sitesById.get(device.siteId);
      return [device.name, deviceType(device), site ? `${site.code} ${site.name}` : "", device.ip ?? "", device.publicIp ?? "", device.vendor, device.model, device.environment, RESOURCE_STATUS_LABEL[device.status], RESOURCE_SOURCE_LABEL[device.source], device.lastSeenAt ?? ""];
    }),
  ]);

  // One message for every panel while loading / on error / when empty.
  const panelMessage = devicesQuery.isPending
    ? "Loading devices…"
    : devicesQuery.isError
      ? <span>Could not load network devices: {getApiErrorMessage(devicesQuery.error)}. <button type="button" onClick={refresh} className="font-semibold text-primary hover:underline">Retry</button></span>
      : total === 0
        ? "No network devices yet. Switches, routers, firewalls and access points appear here once they are added or discovered."
        : null;

  const selectClass = "h-9 w-[8.5rem] text-[0.75rem]";

  return (
    <div className="space-y-2.5 pb-3">
      <PageHeader
        breadcrumbs={["Infrastructure", "Network Devices"]}
        title="Network Devices"
        subtitle="Switches, routers, firewalls and access points across your sites"
        showRefresh={false}
        actions={<><Button onClick={() => setAddOpen(true)}><Plus size={16} />Add Device</Button><Button variant="outline" onClick={refresh} disabled={refreshing} aria-label="Refresh devices"><RefreshCw size={16} className={refreshing ? "animate-spin" : undefined} /></Button></>}
      />

      <section aria-label="Network device summary" className="grid grid-cols-2 gap-2 lg:grid-cols-5">
        {stats.map((item) => <MetricCard key={item.label} item={item} className="h-[5.5rem]" labelClassName="text-[0.75rem] leading-4" valueClassName="text-[1.5rem] leading-7" trendClassName="text-[0.6875rem] leading-4" />)}
      </section>

      <section aria-label="Network device breakdown" className="grid gap-2.5 xl:grid-cols-[1.5fr_1fr_1fr]">
        <Panel title="Devices by Site" className="min-w-0">
          <div className="relative isolate mt-2 flex min-h-[12rem] flex-1 overflow-hidden rounded-lg">
            {panelMessage ? <Message>{panelMessage}</Message> : <NocOsmMap sites={mapSites} />}
          </div>
        </Panel>
        <Panel title="Device Types" className="min-w-0">
          {panelMessage ? <Message>{panelMessage}</Message> : <CountBars rows={types} total={total} />}
        </Panel>
        <Panel title="Manufacturers" className="min-w-0">
          {panelMessage ? <Message>{panelMessage}</Message> : <CountBars rows={vendors} total={total} />}
        </Panel>
      </section>

      <Panel title="Network Devices List" className="min-w-0">
        <div className="flex flex-wrap items-center gap-2 pt-2 pb-3">
          <label className="flex h-9 min-w-[12rem] flex-1 items-center gap-2 rounded-md border border-input bg-card px-2.5 text-muted-foreground focus-within:ring-2 focus-within:ring-ring">
            <Search size={14} aria-hidden="true" />
            <input type="search" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Search name, IP, vendor or tag…" aria-label="Search devices" className="w-full min-w-0 bg-transparent text-[0.75rem] text-foreground outline-none placeholder:text-muted-foreground" />
          </label>
          <Select value={status} onValueChange={setStatus}>
            <SelectTrigger className={selectClass} aria-label="Filter by status"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Status: All</SelectItem>
              {RESOURCE_STATUSES.map((s) => <SelectItem key={s} value={s}>{RESOURCE_STATUS_LABEL[s]}</SelectItem>)}
            </SelectContent>
          </Select>
          <Select value={type} onValueChange={setType}>
            <SelectTrigger className={selectClass} aria-label="Filter by device type"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Type: All</SelectItem>
              {types.map((t) => <SelectItem key={t.name} value={t.name}>{t.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <Select value={siteId} onValueChange={setSiteId}>
            <SelectTrigger className={selectClass} aria-label="Filter by site"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Site: All</SelectItem>
              {deviceSites.map((site) => <SelectItem key={site.id} value={site.id}>{site.code} · {site.city || site.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <Button variant="outline" className="h-9" onClick={exportCsv} disabled={filtered.length === 0}><Download size={13} aria-hidden="true" />Export</Button>
        </div>
        {panelMessage
          ? <Message>{panelMessage}</Message>
          : filtered.length === 0
            ? <Message>No devices match these filters.</Message>
            : <ResourcesTable resources={filtered} sitesById={sitesById} detailLabel="Device Type" />}
        <p className="mt-2 border-t border-border pt-2 text-[0.6875rem] text-muted-foreground">
          {devicesQuery.isSuccess && total > 0 && `${filtered.length} of ${total} devices · `}Latency, uptime and interface health arrive with the site collector (Phase 3).
        </p>
      </Panel>

      <ResourceFormDialog open={addOpen} onOpenChange={setAddOpen} kind="network" />
    </div>
  );
}
