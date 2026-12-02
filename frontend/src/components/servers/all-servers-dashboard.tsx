"use client";

import { useMemo, useState, type ReactNode } from "react";
import { Download, Plus, RefreshCw, Search } from "lucide-react";

import { PageHeader } from "@/components/layout/page-header";
import { ResourceFormDialog } from "@/components/resources/resource-form-dialog";
import { ResourcesTable } from "@/components/resources/resources-table";
import { MetricCard } from "@/components/shared/metric-card";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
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
  resourceAttr,
  resourceMatches,
} from "@/utils/resourceStats";
import { percentOf } from "@/utils/siteStats";

const ALL = "all";

function downloadCsv(filename: string, rows: string[][]) {
  const csv = rows.map((row) => row.map((value) => `"${String(value).replaceAll('"', '""')}"`).join(",")).join("\n");
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
  link.download = filename;
  link.click();
  URL.revokeObjectURL(link.href);
}

const csvHeaders = ["Server", "Hostname", "Site", "IP", "Public IP", "Vendor", "Model", "OS", "Environment", "Status", "Source", "Last Seen"];

function serverToCsvRow(server: Resource, site: Site | undefined): string[] {
  return [
    server.name,
    server.hostname,
    site ? `${site.code} ${site.name}` : "",
    server.ip ?? "",
    server.publicIp ?? "",
    server.vendor,
    server.model,
    resourceAttr(server, "os"),
    server.environment,
    RESOURCE_STATUS_LABEL[server.status],
    RESOURCE_SOURCE_LABEL[server.source],
    server.lastSeenAt ?? "",
  ];
}

function TableMessage({ children }: { children: ReactNode }) {
  return <div className="grid min-h-[10rem] place-items-center px-4 text-center text-[0.75rem] text-muted-foreground">{children}</div>;
}

export function AllServersDashboard() {
  const serversQuery = useResources({ kind: "server" });
  const sitesQuery = useSites();
  const servers = useMemo(() => serversQuery.data ?? [], [serversQuery.data]);
  const sitesById = useMemo(() => new Map((sitesQuery.data ?? []).map((site) => [site.id, site])), [sitesQuery.data]);

  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<string>(ALL);
  const [siteId, setSiteId] = useState<string>(ALL);
  const [environment, setEnvironment] = useState<string>(ALL);
  const [addOpen, setAddOpen] = useState(false);

  // Filter options come from the data, so they never offer a value with zero rows.
  const siteOptions = useMemo(
    () => [...new Set(servers.map((server) => server.siteId))].map((id) => sitesById.get(id)).filter((site): site is Site => Boolean(site)).sort((a, b) => a.code.localeCompare(b.code)),
    [servers, sitesById],
  );
  const environmentOptions = useMemo(() => [...new Set(servers.map((server) => server.environment).filter(Boolean))].sort(), [servers]);

  const filtered = useMemo(
    () => servers.filter((server) =>
      resourceMatches(server, search)
      && (status === ALL || server.status === status)
      && (siteId === ALL || server.siteId === siteId)
      && (environment === ALL || server.environment === environment)),
    [servers, search, status, siteId, environment],
  );

  const counts = useMemo(() => countResourcesBy(servers, "status"), [servers]);
  const total = servers.length;
  const value = (n: number | undefined) => (serversQuery.isPending ? "—" : `${n ?? 0}`);
  const stats: MetricStat[] = [
    { label: "Total Servers", value: value(total), change: `Across ${siteOptions.length} ${siteOptions.length === 1 ? "site" : "sites"}`, trend: "flat", tone: "blue", icon: "server" },
    { label: "Online", value: value(counts.online), change: `${percentOf(counts.online ?? 0, total)} of total`, trend: "flat", tone: "green", icon: "online" },
    { label: "Degraded", value: value(counts.degraded), change: `${percentOf(counts.degraded ?? 0, total)} of total`, trend: "flat", tone: "amber", icon: "warning" },
    { label: "Offline", value: value(counts.offline), change: `${percentOf(counts.offline ?? 0, total)} of total`, trend: "flat", tone: "red", icon: "offline" },
    { label: "In Maintenance", value: value(counts.maintenance), change: `${percentOf(counts.maintenance ?? 0, total)} of total`, trend: "flat", tone: "blue", icon: "calendar-clock" },
    { label: "Pending Approval", value: value(counts.pending), change: "Discovered, not approved", trend: "flat", tone: "purple", icon: "boxes" },
  ];

  const refreshing = serversQuery.isFetching || sitesQuery.isFetching;
  const refresh = () => { void serversQuery.refetch(); void sitesQuery.refetch(); };
  const exportCsv = () => downloadCsv("nexus-servers.csv", [csvHeaders, ...filtered.map((server) => serverToCsvRow(server, sitesById.get(server.siteId)))]);

  let body: ReactNode;
  if (serversQuery.isPending) body = <TableMessage>Loading servers…</TableMessage>;
  else if (serversQuery.isError) body = <TableMessage><span>Could not load servers: {getApiErrorMessage(serversQuery.error)}. <button type="button" onClick={refresh} className="font-semibold text-primary hover:underline">Retry</button></span></TableMessage>;
  else if (total === 0) body = <TableMessage>No servers yet. Servers appear here once they are added to a site or reported by the monitoring agent.</TableMessage>;
  else if (filtered.length === 0) body = <TableMessage>No servers match these filters.</TableMessage>;
  else body = <div className="px-3 pt-2"><ResourcesTable resources={filtered} sitesById={sitesById} detailLabel="Operating System" /></div>;

  const selectClass = "h-[2.375rem] w-[9rem] text-[0.75rem]";

  return (
    <div className="min-w-0">
      <PageHeader breadcrumbs={["Infrastructure", "All Servers"]} title="All Servers" subtitle="Every server across your sites, from the resource inventory" showRefresh={false} />

      <section aria-label="Fleet summary" className="grid grid-cols-2 gap-2 sm:grid-cols-3 sm:gap-2.5 xl:grid-cols-6">
        {stats.map((item) => <MetricCard key={item.label} item={item} className="h-[5.375rem]" labelClassName="text-[0.6875rem]" trendClassName="text-[0.625rem]" />)}
      </section>

      <Card className="mt-2.5 overflow-hidden">
        <div className="flex flex-wrap items-center gap-2.5 border-b border-border p-3">
          <label className="flex h-[2.375rem] min-w-[13.75rem] flex-1 cursor-text items-center gap-2.5 rounded-md border border-input bg-card px-3 text-muted-foreground transition-colors focus-within:ring-2 focus-within:ring-ring">
            <Search size={16} aria-hidden="true" />
            <input type="search" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Search servers, hostnames, IPs, vendors or tags..." aria-label="Search servers" className="w-full min-w-0 bg-transparent text-[0.8125rem] text-foreground outline-none placeholder:text-muted-foreground" />
          </label>
          <Select value={status} onValueChange={setStatus}>
            <SelectTrigger className={selectClass} aria-label="Filter by status"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Status: All</SelectItem>
              {RESOURCE_STATUSES.map((s) => <SelectItem key={s} value={s}>{RESOURCE_STATUS_LABEL[s]}</SelectItem>)}
            </SelectContent>
          </Select>
          <Select value={siteId} onValueChange={setSiteId}>
            <SelectTrigger className={selectClass} aria-label="Filter by site"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Site: All</SelectItem>
              {siteOptions.map((site) => <SelectItem key={site.id} value={site.id}>{site.code} · {site.city || site.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <Select value={environment} onValueChange={setEnvironment}>
            <SelectTrigger className={selectClass} aria-label="Filter by environment"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Environment: All</SelectItem>
              {environmentOptions.map((env) => <SelectItem key={env} value={env}>{env}</SelectItem>)}
            </SelectContent>
          </Select>
          <div className="ml-auto flex gap-2">
            <Button onClick={() => setAddOpen(true)}><Plus size={13} aria-hidden="true" />Add Server</Button>
            <Button variant="outline" onClick={exportCsv} disabled={filtered.length === 0}><Download size={13} aria-hidden="true" />Export</Button>
            <Button variant="outline" onClick={refresh} disabled={refreshing} aria-label="Refresh servers"><RefreshCw size={14} className={refreshing ? "animate-spin" : undefined} /></Button>
          </div>
        </div>
        {body}
        <p className="mx-3 mb-3 mt-2 border-t border-border pt-2 text-[0.6875rem] text-muted-foreground">
          {serversQuery.isSuccess && total > 0 && `${filtered.length} of ${total} servers · `}CPU, memory, disk and uptime arrive with the monitoring agent (Phase 3).
        </p>
      </Card>

      <ResourceFormDialog open={addOpen} onOpenChange={setAddOpen} kind="server" />
    </div>
  );
}
