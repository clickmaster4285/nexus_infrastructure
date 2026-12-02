"use client";

import { useMemo, useState, type ReactNode } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { useRouter } from "next/navigation";
import axios from "axios";
import { Download, Pencil, Plus, RefreshCw, Search } from "lucide-react";

import { InstallAgentDialog } from "@/components/agents/install-agent-dialog";
import { SiteFormDialog } from "@/components/infrastructure/site-form-dialog";
import { PanelMessage, SiteStatusBadge, siteLocation } from "@/components/infrastructure/site-ui";
import { PageHeader } from "@/components/layout/page-header";
import { ResourceFormDialog } from "@/components/resources/resource-form-dialog";
import { ResourcesTable } from "@/components/resources/resources-table";
import { CountryFlag } from "@/components/shared/country-flag";
import { MetricCard } from "@/components/shared/metric-card";
import { Panel } from "@/components/shared/panel";
import { Button } from "@/components/ui/button";
import { useResources } from "@/hooks/useResources";
import { useSite } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import { RESOURCE_KINDS, type ResourceKind } from "@/lib/resources-api";
import type { MetricStat } from "@/mocks/dashboard";
import { RESOURCE_KIND_LABEL, countResourcesBy, resourceMatches } from "@/utils/resourceStats";
import { siteToMapSite } from "@/utils/siteStats";

const NocOsmMap = dynamic(
  () => import("@/components/live-operations/noc-osm-map").then((module) => module.NocOsmMap),
  { ssr: false, loading: () => <div className="grid h-full min-h-[13.75rem] place-items-center rounded-md bg-card text-[0.75rem] text-muted-foreground">Loading map…</div> },
);

const SITES_PATH = "/infrastructure/server-sites";
const dateFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric", hour: "2-digit", minute: "2-digit" });

function InfoRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[7rem_minmax(0,1fr)] items-center gap-3 border-b border-border/70 py-2 text-[0.75rem] last:border-0">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-foreground">{children}</dd>
    </div>
  );
}

export function SiteDetailDashboard({ siteId }: { siteId: string }) {
  const router = useRouter();
  const siteQuery = useSite(siteId);
  const resourcesQuery = useResources({ siteId });
  const site = siteQuery.data;
  const resources = useMemo(() => resourcesQuery.data ?? [], [resourcesQuery.data]);

  const [kind, setKind] = useState<ResourceKind | "all">("all");
  const [search, setSearch] = useState("");
  const [formOpen, setFormOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [installOpen, setInstallOpen] = useState(false);

  const kindCounts = useMemo(() => countResourcesBy(resources, "kind"), [resources]);
  const statusCounts = useMemo(() => countResourcesBy(resources, "status"), [resources]);
  const visible = useMemo(
    () => resources.filter((resource) => (kind === "all" || resource.kind === kind) && resourceMatches(resource, search)),
    [resources, kind, search],
  );
  const mapSites = useMemo(() => (site ? [siteToMapSite(site)] : []), [site]);

  const refreshing = siteQuery.isFetching || resourcesQuery.isFetching;
  const refresh = () => { void siteQuery.refetch(); void resourcesQuery.refetch(); };

  if (siteQuery.isPending) {
    return <div className="flex flex-col gap-3 pb-3"><PageHeader breadcrumbs={["Infrastructure", "Server Sites", "…"]} breadcrumbLinks={{ "Server Sites": SITES_PATH }} title="Loading site…" subtitle="" showRefresh={false} /><PanelMessage>Loading site…</PanelMessage></div>;
  }

  if (siteQuery.isError || !site) {
    const notFound = axios.isAxiosError(siteQuery.error) && (siteQuery.error.response?.status === 404 || siteQuery.error.response?.status === 400);
    return (
      <div className="flex flex-col gap-3 pb-3">
        <PageHeader breadcrumbs={["Infrastructure", "Server Sites", "Not found"]} breadcrumbLinks={{ "Server Sites": SITES_PATH }} title={notFound ? "Site not found" : "Could not load site"} subtitle="" showRefresh={false} />
        <PanelMessage>
          <span>
            {notFound ? "This site does not exist or was deleted." : getApiErrorMessage(siteQuery.error)}{" "}
            <Link href={SITES_PATH} className="font-semibold text-primary hover:underline">Back to Server Sites</Link>
          </span>
        </PanelMessage>
      </div>
    );
  }

  const count = (value: number | undefined) => (resourcesQuery.isPending ? "—" : `${value ?? 0}`);
  const stats: MetricStat[] = [
    { label: "Total Resources", value: count(resources.length), change: "At this site", trend: "flat", tone: "blue", icon: "boxes" },
    { label: "Servers", value: count(kindCounts.server), change: "Physical and virtual", trend: "flat", tone: "blue", icon: "server" },
    { label: "Network Devices", value: count(kindCounts.network), change: "Switches, routers, firewalls", trend: "flat", tone: "purple", icon: "router" },
    { label: "IoT Devices", value: count(kindCounts.iot), change: "Sensors, UPS, …", trend: "flat", tone: "green", icon: "cpu" },
    { label: "Storage", value: count(kindCounts.storage), change: "NAS, SAN, arrays", trend: "flat", tone: "amber", icon: "storage" },
    { label: "Pending Approval", value: count(statusCounts.pending), change: "Discovered, not approved", trend: "flat", tone: "red", icon: "warning" },
  ];

  const kindTabs: Array<{ value: ResourceKind | "all"; label: string; count: number }> = [
    { value: "all", label: "All", count: resources.length },
    ...RESOURCE_KINDS.filter((k) => (kindCounts[k] ?? 0) > 0).map((k) => ({ value: k, label: RESOURCE_KIND_LABEL[k], count: kindCounts[k] ?? 0 })),
  ];

  let resourcesBody: ReactNode;
  if (resourcesQuery.isPending) resourcesBody = <PanelMessage>Loading resources…</PanelMessage>;
  else if (resourcesQuery.isError) resourcesBody = <PanelMessage><span>Could not load resources: {getApiErrorMessage(resourcesQuery.error)}. <button type="button" onClick={() => void resourcesQuery.refetch()} className="font-semibold text-primary hover:underline">Retry</button></span></PanelMessage>;
  else if (resources.length === 0) resourcesBody = <PanelMessage><span>No resources at this site yet. <button type="button" onClick={() => setAddOpen(true)} className="font-semibold text-primary hover:underline">Add the first one</button>, or wait for the agent to discover them.</span></PanelMessage>;
  else if (visible.length === 0) resourcesBody = <PanelMessage>No resources match this filter.</PanelMessage>;
  else resourcesBody = <ResourcesTable resources={visible} showKind />;

  return (
    <div className="flex flex-col gap-3 pb-3">
      <PageHeader
        breadcrumbs={["Infrastructure", "Server Sites", site.code]}
        breadcrumbLinks={{ "Server Sites": SITES_PATH }}
        title={site.name}
        subtitle={`${site.code} · ${siteLocation(site)}`}
        statusBadge={<SiteStatusBadge status={site.status} />}
        showRefresh={false}
        actions={<>
          <Button onClick={() => setAddOpen(true)}><Plus size={16} />Add Resource</Button>
          <Button variant="outline" onClick={() => setInstallOpen(true)}><Download size={16} />Install Agent</Button>
          <Button variant="outline" onClick={() => setFormOpen(true)}><Pencil size={16} />Edit Site</Button>
          <Button variant="outline" onClick={refresh} disabled={refreshing} aria-label="Refresh site"><RefreshCw size={16} className={refreshing ? "animate-spin" : undefined} /></Button>
        </>}
      />

      <section aria-label="Site resource summary" className="grid grid-cols-2 items-stretch gap-4 sm:grid-cols-3 xl:grid-cols-6">
        {stats.map((item) => <MetricCard key={item.label} item={item} />)}
      </section>

      <section aria-label="Site details" className="grid items-stretch gap-3 xl:grid-cols-[1fr_1.6fr]">
        <Panel title="Site Information" className="min-w-0 p-4">
          <dl className="mt-1">
            <InfoRow label="Code"><span className="font-semibold">{site.code}</span></InfoRow>
            <InfoRow label="Status"><SiteStatusBadge status={site.status} /></InfoRow>
            <InfoRow label="Location"><span className="inline-flex items-center gap-2"><CountryFlag code={site.countryCode} name={site.country || site.countryCode} />{siteLocation(site)}</span></InfoRow>
            <InfoRow label="Coordinates"><span className="tabular-nums">{site.lat.toFixed(4)}, {site.lng.toFixed(4)}</span></InfoRow>
            <InfoRow label="Created">{dateFormat.format(new Date(site.createdAt))}</InfoRow>
            <InfoRow label="Last updated">{dateFormat.format(new Date(site.updatedAt))}</InfoRow>
          </dl>
        </Panel>
        <Panel title="Location" className="min-h-[16rem] min-w-0">
          <div className="relative isolate mt-2 flex min-h-[13.5rem] flex-1 overflow-hidden rounded-lg">
            <NocOsmMap sites={mapSites} center={[site.lat, site.lng]} initialZoom={5} />
          </div>
        </Panel>
      </section>

      <Panel title="Resources at this Site" className="min-w-0">
        <div className="flex flex-wrap items-center gap-2 pt-2 pb-3">
          <div role="tablist" aria-label="Filter by kind" className="flex flex-wrap gap-1">
            {kindTabs.map((tab) => (
              <button
                key={tab.value}
                type="button"
                role="tab"
                aria-selected={kind === tab.value}
                onClick={() => setKind(tab.value)}
                className={`rounded-md px-2.5 py-1.5 text-[0.75rem] font-medium transition-colors ${kind === tab.value ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground"}`}
              >
                {tab.label} <span className="tabular-nums opacity-80">{tab.count}</span>
              </button>
            ))}
          </div>
          <label className="ml-auto flex h-[2.125rem] w-full max-w-[16rem] items-center gap-2 rounded-md border border-input bg-card px-2.5 text-muted-foreground focus-within:ring-2 focus-within:ring-ring">
            <Search size={14} aria-hidden="true" />
            <input type="search" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Search name, IP, vendor…" aria-label="Search resources" className="w-full min-w-0 bg-transparent text-[0.75rem] text-foreground outline-none placeholder:text-muted-foreground" />
          </label>
        </div>
        {resourcesBody}
        <p className="mt-2 border-t border-border pt-2 text-[0.6875rem] text-muted-foreground">CPU, memory, uptime and other live metrics arrive with the monitoring agent (Phase 3).</p>
      </Panel>

      <ResourceFormDialog open={addOpen} onOpenChange={setAddOpen} siteId={site.id} />
      <InstallAgentDialog open={installOpen} onOpenChange={setInstallOpen} siteId={site.id} />

      <SiteFormDialog
        open={formOpen}
        onOpenChange={setFormOpen}
        site={site}
        onSaved={(_saved, mode) => { if (mode === "deleted") router.push(SITES_PATH); }}
      />
    </div>
  );
}
