"use client";

import Link from "next/link";
import { Box, Cpu, HardDrive, Network, Server, type LucideIcon } from "lucide-react";

import { AgentOfflineBadge } from "@/components/resources/agent-panel";
import { useNow } from "@/hooks/useNow";
import type { Resource, ResourceKind, ResourceStatus } from "@/lib/resources-api";
import type { Site } from "@/lib/sites-api";
import {
  RESOURCE_KIND_LABEL,
  RESOURCE_SOURCE_LABEL,
  RESOURCE_STATUS_COLOR,
  RESOURCE_STATUS_LABEL,
  lastSeenLabel,
  resourceDetail,
  resourceDetailPath,
} from "@/utils/resourceStats";
import { siteDetailPath } from "@/utils/siteStats";

export const RESOURCE_KIND_ICON: Record<ResourceKind, LucideIcon> = {
  server: Server,
  network: Network,
  iot: Cpu,
  storage: HardDrive,
  other: Box,
};

export function ResourceStatusBadge({ status }: { status: ResourceStatus }) {
  const style: Record<ResourceStatus, string> = {
    online: "bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300",
    degraded: "bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300",
    offline: "bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300",
    maintenance: "bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300",
    pending: "bg-muted text-muted-foreground",
  };
  return <span className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2 py-1 text-[0.6875rem] font-semibold ${style[status]}`}><i className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: RESOURCE_STATUS_COLOR[status] }} />{RESOURCE_STATUS_LABEL[status]}</span>;
}

interface ResourcesTableProps {
  resources: Resource[];
  /** Show a Kind column (Site Detail lists every kind; All Servers doesn't need it). */
  showKind?: boolean;
  /** Pass to show a Site column that links to the site's detail page. */
  sitesById?: Map<string, Site>;
  /** Label for the Details column: OS for servers, device type otherwise. */
  detailLabel?: string;
}

/**
 * Inventory table for resources from `/api/resources`. Only stored fields –
 * CPU / memory / uptime are metrics and arrive in Phase 3.
 */
export function ResourcesTable({ resources, showKind = false, sitesById, detailLabel = "Details" }: ResourcesTableProps) {
  // Ticks so "last seen" labels and the agent-offline badge stay current.
  const now = useNow(15_000);
  const headings = ["Name / Hostname", showKind && "Kind", sitesById && "Site", "IP Address", "Vendor / Model", detailLabel, "Environment", "Status", "Source / Last Seen"].filter(Boolean) as string[];

  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[56rem] text-left text-[0.75rem]">
        <thead>
          <tr className="border-b border-border text-muted-foreground">
            {headings.map((heading) => <th key={heading} scope="col" className="whitespace-nowrap px-2 pb-2 font-semibold">{heading}</th>)}
          </tr>
        </thead>
        <tbody>
          {resources.map((resource) => {
            const KindIcon = RESOURCE_KIND_ICON[resource.kind];
            const site = sitesById?.get(resource.siteId);
            const vendorModel = [resource.vendor, resource.model].filter(Boolean).join(" ");
            return (
              <tr key={resource.id} className="h-[3rem] border-b border-border/70 last:border-0">
                <td className="px-2">
                  <div className="flex min-w-0 items-center gap-2">
                    {!showKind && <KindIcon size={15} className="shrink-0 text-muted-foreground" aria-hidden="true" />}
                    <div className="min-w-0">
                      <Link href={resourceDetailPath(resource.id)} className="block truncate font-semibold text-foreground hover:text-primary hover:underline">{resource.name}</Link>
                      {resource.hostname && <div className="truncate text-[0.6875rem] text-muted-foreground">{resource.hostname}</div>}
                    </div>
                  </div>
                </td>
                {showKind && (
                  <td className="whitespace-nowrap px-2 text-foreground">
                    <span className="inline-flex items-center gap-1.5"><KindIcon size={14} className="text-muted-foreground" aria-hidden="true" />{RESOURCE_KIND_LABEL[resource.kind]}</span>
                  </td>
                )}
                {sitesById && (
                  <td className="whitespace-nowrap px-2">
                    {site
                      ? <Link href={siteDetailPath(site.id)} className="font-medium text-primary hover:underline">{site.code}<span className="ml-1 font-normal text-muted-foreground">{site.city}</span></Link>
                      : <span className="text-muted-foreground">—</span>}
                  </td>
                )}
                <td className="whitespace-nowrap px-2 tabular-nums text-foreground">
                  {resource.ip ?? "—"}
                  {resource.publicIp && <div className="text-[0.6875rem] text-muted-foreground">{resource.publicIp} public</div>}
                </td>
                <td className="whitespace-nowrap px-2 text-muted-foreground">{vendorModel || "—"}</td>
                <td className="whitespace-nowrap px-2 text-muted-foreground">{resourceDetail(resource) || "—"}</td>
                <td className="whitespace-nowrap px-2 text-muted-foreground">{resource.environment || "—"}</td>
                <td className="px-2"><span className="inline-flex flex-wrap items-center gap-1"><ResourceStatusBadge status={resource.status} /><AgentOfflineBadge resource={resource} now={now} /></span></td>
                <td className="whitespace-nowrap px-2 text-muted-foreground">
                  <span className="text-foreground">{RESOURCE_SOURCE_LABEL[resource.source]}</span>
                  <div className="text-[0.6875rem]">{lastSeenLabel(resource.lastSeenAt, now)}</div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
