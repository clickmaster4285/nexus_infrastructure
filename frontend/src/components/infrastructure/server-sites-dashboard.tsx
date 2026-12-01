"use client";

import { useMemo, useState, type ComponentType, type ReactNode, type SVGProps } from "react";
import dynamic from "next/dynamic";
import { Globe2, MoreVertical, Plus, RefreshCw } from "lucide-react";
import * as Flags from "country-flag-icons/react/3x2";
import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from "recharts";

import { PageHeader } from "@/components/layout/page-header";
import { MetricCard } from "@/components/shared/metric-card";
import { Panel } from "@/components/shared/panel";
import { Button } from "@/components/ui/button";
import { useSites } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import { SITE_STATUSES, type Site, type SiteStatus } from "@/lib/sites-api";
import type { MetricStat } from "@/mocks/dashboard";
import {
  SITE_STATUS_COLOR,
  SITE_STATUS_LABEL,
  countSitesByStatus,
  groupSitesByCountry,
  percentOf,
  siteToMapSite,
} from "@/utils/siteStats";

const NocOsmMap = dynamic(
  () => import("@/components/live-operations/noc-osm-map").then((module) => module.NocOsmMap),
  { ssr: false, loading: () => <div className="grid h-full min-h-[13.75rem] place-items-center rounded-md bg-card text-[0.75rem] text-muted-foreground">Loading map…</div> },
);

const FlagComponents = Flags as unknown as Record<
  string,
  ComponentType<SVGProps<SVGSVGElement> & { title?: string }> | undefined
>;

const dateFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric" });

function StatusDonut({ data, centerValue, centerLabel }: { data: { name: string; value: number; color: string }[]; centerValue: string; centerLabel: string }) {
  return (
    <div className="flex min-h-[9.5rem] min-w-0 flex-1 items-center gap-2">
      <div className="relative h-[9rem] w-[52%] max-w-[10.5rem] shrink-0">
        <ResponsiveContainer width="100%" height="100%">
          <PieChart>
            <Pie data={data} dataKey="value" nameKey="name" innerRadius="64%" outerRadius="91%" paddingAngle={1} stroke="none">
              {data.map((item) => <Cell key={item.name} fill={item.color} />)}
            </Pie>
            <Tooltip contentStyle={{ border: "0.0625rem solid var(--border)", borderRadius: 8, fontSize: 12, background: "var(--popover)" }} />
          </PieChart>
        </ResponsiveContainer>
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
          <b className="font-display text-[1.375rem] font-extrabold leading-tight text-foreground">{centerValue}</b>
          <span className="text-center text-[0.6875rem] text-muted-foreground">{centerLabel}</span>
        </div>
      </div>
      <div className="min-w-0 flex-1 space-y-2.5">
        {data.map((item) => <div key={item.name} className="grid grid-cols-[9px_minmax(0,1fr)_auto] items-center gap-2 text-[0.75rem]"><i className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: item.color }} /><span className="truncate text-foreground">{item.name}</span><b className="tabular-nums text-foreground">{item.value}</b></div>)}
      </div>
    </div>
  );
}

function StatusBadge({ status }: { status: SiteStatus }) {
  const style: Record<SiteStatus, string> = {
    healthy: "bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300",
    degraded: "bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300",
    offline: "bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300",
    maintenance: "bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300",
  };
  return <span className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2 py-1 text-[0.6875rem] font-semibold ${style[status]}`}><i className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: SITE_STATUS_COLOR[status] }} />{SITE_STATUS_LABEL[status]}</span>;
}

function CountryFlag({ code, name }: { code: string; name: string }) {
  const Flag = code ? FlagComponents[code] : undefined;

  if (!Flag) {
    return (
      <span
        role="img"
        aria-label={`${name} flag unavailable`}
        className="grid h-[1.125rem] w-6 shrink-0 place-items-center rounded-[0.1875rem] bg-muted text-[0.5625rem] font-semibold text-muted-foreground shadow-[0_0_0_1px_rgba(0,0,0,0.08)]"
      >
        {code || "—"}
      </span>
    );
  }

  return (
    <Flag
      title={`${name} flag`}
      aria-label={`${name} flag`}
      className="h-[1.125rem] w-6 shrink-0 rounded-[0.1875rem] shadow-[0_0_0_1px_rgba(0,0,0,0.08)]"
    />
  );
}

function PanelMessage({ children }: { children: ReactNode }) {
  return <div className="grid min-h-[9rem] flex-1 place-items-center px-4 text-center text-[0.75rem] text-muted-foreground">{children}</div>;
}

function siteLocation(site: Site): string {
  return [site.city, site.country].filter(Boolean).join(", ") || "—";
}

export function ServerSitesDashboard() {
  const { data: sites = [], isPending, isError, error, refetch, isFetching } = useSites();
  const [notice, setNotice] = useState("");
  const showNotice = (message: string) => { setNotice(message); window.setTimeout(() => setNotice(""), 2600); };

  const counts = useMemo(() => countSitesByStatus(sites), [sites]);
  const countries = useMemo(() => groupSitesByCountry(sites), [sites]);
  const mapSites = useMemo(() => sites.map(siteToMapSite), [sites]);
  const total = sites.length;

  const stats: MetricStat[] = [
    { label: "Total Server Sites", value: isPending ? "—" : `${total}`, change: "Configured", trend: "flat", tone: "blue", icon: "server" },
    { label: "Countries", value: isPending ? "—" : `${countries.length}`, change: "With a site", trend: "flat", tone: "purple", icon: "globe" },
    { label: "Healthy Sites", value: isPending ? "—" : `${counts.healthy}`, change: `${percentOf(counts.healthy, total)} of total`, trend: "flat", tone: "green", icon: "online" },
    { label: "Degraded Sites", value: isPending ? "—" : `${counts.degraded}`, change: `${percentOf(counts.degraded, total)} of total`, trend: "flat", tone: "amber", icon: "warning" },
    { label: "Offline Sites", value: isPending ? "—" : `${counts.offline}`, change: `${percentOf(counts.offline, total)} of total`, trend: "flat", tone: "red", icon: "offline" },
    { label: "In Maintenance", value: isPending ? "—" : `${counts.maintenance}`, change: `${percentOf(counts.maintenance, total)} of total`, trend: "flat", tone: "blue", icon: "calendar-clock" },
  ];

  const statusData = SITE_STATUSES.map((status) => ({ name: SITE_STATUS_LABEL[status], value: counts[status], color: SITE_STATUS_COLOR[status] }));

  const stateMessage = isPending
    ? "Loading sites…"
    : isError
      ? <span>Could not load sites: {getApiErrorMessage(error)}. <button type="button" onClick={() => void refetch()} className="font-semibold text-primary hover:underline">Retry</button></span>
      : total === 0
        ? "No sites yet. Add your first server site."
        : null;

  return (
    <div className="flex flex-col gap-3 pb-3">
      <PageHeader
        breadcrumbs={["Infrastructure", "Server Sites"]}
        title="Server Sites"
        subtitle="Data centers, offices and edge locations. Servers and devices are attached to a site."
        actions={<>
          <Button onClick={() => showNotice("The Add Server Site form is the next step.")}><Plus size={16} />Add Server Site</Button>
          <Button variant="outline" onClick={() => document.getElementById("global-server-sites")?.scrollIntoView({ behavior: "smooth", block: "center" })}><Globe2 size={16} />View Map</Button>
          <Button variant="outline" onClick={() => void refetch()} disabled={isFetching} aria-label="Refresh sites"><RefreshCw size={16} className={isFetching ? "animate-spin" : undefined} /></Button>
        </>}
      />

      <section aria-label="Server site summary" className="grid grid-cols-2 items-stretch gap-4 sm:grid-cols-3 xl:grid-cols-6">
        {stats.map((item) => <MetricCard key={item.label} item={item} />)}
      </section>

      <section aria-label="Global server site status" className="grid items-stretch gap-3 xl:grid-cols-[2.1fr_0.95fr_1.05fr]">
        <Panel title="Global Infrastructure Map" className="min-h-[18.125rem] min-w-0" action={<div className="hidden items-center gap-2 xl:flex">{SITE_STATUSES.map((status) => <span key={status} className="flex items-center gap-1 whitespace-nowrap text-[0.6875rem] text-muted-foreground"><i className="h-2 w-2 rounded-full" style={{ backgroundColor: SITE_STATUS_COLOR[status] }} />{SITE_STATUS_LABEL[status]}</span>)}</div>}>
          <div id="global-server-sites" className="relative mt-2 flex min-h-[15.5rem] flex-1 overflow-hidden rounded-lg">
            {stateMessage ? <PanelMessage>{stateMessage}</PanelMessage> : <NocOsmMap sites={mapSites} />}
          </div>
        </Panel>

        <Panel title="Server Sites Overview" className="min-w-0 p-4">
          {stateMessage ? <PanelMessage>{stateMessage}</PanelMessage> : <StatusDonut data={statusData} centerValue={`${total}`} centerLabel="Total sites" />}
        </Panel>

        <Panel title="Server Sites by Country" className="min-w-0 p-4">
          {stateMessage ? <PanelMessage>{stateMessage}</PanelMessage> : (
            <div className="flex min-h-[12rem] flex-1 flex-col justify-between gap-2 pt-3">
              <div className="flex flex-col gap-2">
                {countries.map((country) => (
                  <div key={country.code || country.name} className="grid min-h-6 grid-cols-[24px_minmax(0,1fr)_8px_auto] items-center gap-3 text-[0.75rem]">
                    <CountryFlag code={country.code} name={country.name} />
                    <span className="truncate font-medium text-foreground">{country.name}</span>
                    <i aria-label={`${SITE_STATUS_LABEL[country.status]} status`} className="h-2 w-2 rounded-full" style={{ backgroundColor: SITE_STATUS_COLOR[country.status] }} />
                    <b className="tabular-nums text-foreground">{country.count}</b>
                  </div>
                ))}
              </div>
              <div className="border-t border-border pt-2 text-[0.6875rem] text-muted-foreground">{countries.length} {countries.length === 1 ? "country" : "countries"} · {total} {total === 1 ? "site" : "sites"}</div>
            </div>
          )}
        </Panel>
      </section>

      <Panel title="Server Sites" className="min-w-0">
        {stateMessage ? <PanelMessage>{stateMessage}</PanelMessage> : (
          <div className="overflow-x-auto pt-2">
            <table className="w-full min-w-[45rem] text-left text-[0.75rem]">
              <thead><tr className="border-b border-border text-muted-foreground">{["Code", "Name", "Location", "Status", "Coordinates", "Updated", "Actions"].map((heading) => <th key={heading} className={`whitespace-nowrap px-2 pb-2 font-semibold ${heading === "Actions" ? "text-center" : ""}`}>{heading}</th>)}</tr></thead>
              <tbody>{sites.map((site) => (
                <tr key={site.id} className="h-[2.75rem] border-b border-border/70 last:border-0">
                  <td className="whitespace-nowrap px-2 font-semibold text-foreground">{site.code}</td>
                  <td className="whitespace-nowrap px-2 text-foreground">{site.name}</td>
                  <td className="whitespace-nowrap px-2 text-muted-foreground"><span className="inline-flex items-center gap-2"><CountryFlag code={site.countryCode} name={site.country || site.countryCode} />{siteLocation(site)}</span></td>
                  <td className="px-2"><StatusBadge status={site.status} /></td>
                  <td className="whitespace-nowrap px-2 tabular-nums text-muted-foreground">{site.lat.toFixed(4)}, {site.lng.toFixed(4)}</td>
                  <td className="whitespace-nowrap px-2 text-muted-foreground">{dateFormat.format(new Date(site.updatedAt))}</td>
                  <td className="w-16 px-2 text-center align-middle"><button type="button" aria-label={`More actions for ${site.code}`} onClick={() => showNotice(`Editing ${site.code} comes with the site form.`)} className="mx-auto inline-flex h-8 w-8 items-center justify-center rounded-lg border-0 bg-transparent text-muted-foreground shadow-none transition-colors hover:bg-transparent hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40"><MoreVertical size={18} /></button></td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      {notice && <div role="status" className="fixed bottom-4 right-4 z-[1100] rounded-lg border border-border bg-card px-3 py-2 text-[0.75rem] text-foreground shadow-lg">{notice}</div>}
    </div>
  );
}
