"use client";

import { useMemo, useState, type ReactNode } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import axios from "axios";
import { CheckCircle2, Download, Pencil, RefreshCw } from "lucide-react";

import { InstallAgentDialog } from "@/components/agents/install-agent-dialog";
import { PanelMessage } from "@/components/infrastructure/site-ui";
import { PageHeader } from "@/components/layout/page-header";
import { AgentOfflineBadge, AgentPanel } from "@/components/resources/agent-panel";
import { ResourceFormDialog } from "@/components/resources/resource-form-dialog";
import { ResourceMonitoring } from "@/components/resources/resource-monitoring";
import { RESOURCE_KIND_ICON, ResourceStatusBadge } from "@/components/resources/resources-table";
import { CountryFlag } from "@/components/shared/country-flag";
import { Panel } from "@/components/shared/panel";
import { Button } from "@/components/ui/button";
import { useResourceAgent } from "@/hooks/useAgents";
import { useNow } from "@/hooks/useNow";
import { useResource, useResources, useUpdateResource } from "@/hooks/useResources";
import { useSite } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import type { ResourceKind } from "@/lib/resources-api";
import {
  RESOURCE_KIND_LABEL,
  RESOURCE_SOURCE_LABEL,
  attributeLabel,
  lastSeenLabel,
  resourceDetailPath,
} from "@/utils/resourceStats";
import { siteDetailPath } from "@/utils/siteStats";

/** Where the breadcrumb's middle crumb points for each kind. */
const LIST_FOR_KIND: Partial<Record<ResourceKind, { label: string; href: string }>> = {
  server: { label: "All Servers", href: "/infrastructure/all-servers" },
  network: { label: "Network Devices", href: "/infrastructure/network-devices" },
};

const dateFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric", hour: "2-digit", minute: "2-digit" });

function InfoRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[8rem_minmax(0,1fr)] items-center gap-3 border-b border-border/70 py-2 text-[0.75rem] last:border-0">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-foreground">{children}</dd>
    </div>
  );
}

const dash = (value: string | null | undefined) => (value ? value : <span className="text-muted-foreground">—</span>);

function formatAttribute(value: unknown): string {
  if (value === null || value === undefined) return "—";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

export function ResourceDetailDashboard({ resourceId }: { resourceId: string }) {
  const resourceQuery = useResource(resourceId);
  const resource = resourceQuery.data;
  const siteQuery = useSite(resource?.siteId);
  const siblingsQuery = useResources({ siteId: resource?.siteId }, { enabled: Boolean(resource) });
  const site = siteQuery.data;
  const now = useNow(15_000);
  const router = useRouter();
  const [editOpen, setEditOpen] = useState(false);
  const [installOpen, setInstallOpen] = useState(false);
  const [notice, setNotice] = useState("");
  const approve = useUpdateResource();
  const showNotice = (message: string) => { setNotice(message); window.setTimeout(() => setNotice(""), 2600); };

  const agentQuery = useResourceAgent(resourceId, { enabled: resource?.source === "agent" });
  const canInstallAgent = resource?.kind === "server" && (resource.source === "manual" || agentQuery.data === null);

  const siblings = useMemo(
    () => (resource ? (siblingsQuery.data ?? []).filter((other) => other.id !== resource.id && other.siteId === resource.siteId) : []),
    [siblingsQuery.data, resource],
  );

  const refreshing = resourceQuery.isFetching || siteQuery.isFetching;
  const refresh = () => { void resourceQuery.refetch(); void siteQuery.refetch(); };

  if (resourceQuery.isPending) {
    return <div className="flex flex-col gap-3 pb-3"><PageHeader breadcrumbs={["Infrastructure", "…"]} title="Loading…" subtitle="" showRefresh={false} /><PanelMessage>Loading resource…</PanelMessage></div>;
  }

  if (resourceQuery.isError || !resource) {
    const status = axios.isAxiosError(resourceQuery.error) ? resourceQuery.error.response?.status : undefined;
    const notFound = status === 404 || status === 400;
    return (
      <div className="flex flex-col gap-3 pb-3">
        <PageHeader breadcrumbs={["Infrastructure", "Not found"]} title={notFound ? "Resource not found" : "Could not load resource"} subtitle="" showRefresh={false} />
        <PanelMessage>
          <span>
            {notFound ? "This resource does not exist or was deleted." : getApiErrorMessage(resourceQuery.error)}{" "}
            <Link href="/infrastructure/all-servers" className="font-semibold text-primary hover:underline">Back to All Servers</Link>
          </span>
        </PanelMessage>
      </div>
    );
  }

  const KindIcon = RESOURCE_KIND_ICON[resource.kind];
  const kindLabel = RESOURCE_KIND_LABEL[resource.kind];
  const list = LIST_FOR_KIND[resource.kind];
  const breadcrumbs = list ? ["Infrastructure", list.label, resource.name] : ["Infrastructure", "Server Sites", site?.code ?? "Site", resource.name];
  const breadcrumbLinks: Record<string, string> = list
    ? { [list.label]: list.href }
    : { "Server Sites": "/infrastructure/server-sites", ...(site ? { [site.code]: siteDetailPath(site.id) } : {}) };
  const attributes = Object.entries(resource.attributes);
  const siteLink = site
    ? <Link href={siteDetailPath(site.id)} className="inline-flex items-center gap-2 font-medium text-primary hover:underline"><CountryFlag code={site.countryCode} name={site.country || site.countryCode} />{site.code} · {site.name}</Link>
    : siteQuery.isPending ? "Loading…" : <span className="text-muted-foreground">Unknown site</span>;

  return (
    <div className="flex flex-col gap-3 pb-3">
      <PageHeader
        breadcrumbs={breadcrumbs}
        breadcrumbLinks={breadcrumbLinks}
        title={resource.name}
        subtitle={[kindLabel, resource.hostname, site ? `${site.code} ${site.city}`.trim() : ""].filter(Boolean).join(" · ")}
        icon={<KindIcon size={22} aria-hidden="true" />}
        statusBadge={<span className="inline-flex flex-wrap items-center gap-1.5"><ResourceStatusBadge status={resource.status} /><AgentOfflineBadge resource={resource} now={now} /></span>}
        showRefresh={false}
        actions={<>
          {resource.status === "pending" && (
            <Button
              onClick={() => approve.mutate({ id: resource.id, input: { status: "online" } }, {
                onSuccess: () => showNotice(`${resource.name} approved.`),
                onError: (err) => showNotice(getApiErrorMessage(err, "Could not approve")),
              })}
              disabled={approve.isPending}
            ><CheckCircle2 size={16} />{approve.isPending ? "Approving…" : "Approve"}</Button>
          )}
          {canInstallAgent && <Button variant="outline" onClick={() => setInstallOpen(true)}><Download size={16} />Install Agent</Button>}
          <Button variant="outline" onClick={() => setEditOpen(true)}><Pencil size={16} />Edit</Button>
          <Button variant="outline" onClick={refresh} disabled={refreshing} aria-label="Refresh resource"><RefreshCw size={16} className={refreshing ? "animate-spin" : undefined} /></Button>
        </>}
      />

      <section aria-label="Resource details" className="grid items-start gap-3 xl:grid-cols-[1.2fr_1fr]">
        <Panel title="Overview" className="min-w-0 p-4">
          <dl className="mt-1">
            <InfoRow label="Kind"><span className="inline-flex items-center gap-1.5"><KindIcon size={14} className="text-muted-foreground" aria-hidden="true" />{kindLabel}</span></InfoRow>
            <InfoRow label="Site">{siteLink}</InfoRow>
            <InfoRow label="Status"><ResourceStatusBadge status={resource.status} /></InfoRow>
            <InfoRow label="Hostname">{dash(resource.hostname)}</InfoRow>
            <InfoRow label="IP address"><span className="tabular-nums">{dash(resource.ip)}</span></InfoRow>
            <InfoRow label="Public IP"><span className="tabular-nums">{dash(resource.publicIp)}</span></InfoRow>
            <InfoRow label="Vendor">{dash(resource.vendor)}</InfoRow>
            <InfoRow label="Model">{dash(resource.model)}</InfoRow>
            <InfoRow label="Environment">{dash(resource.environment)}</InfoRow>
            <InfoRow label="Tags">
              {resource.tags.length === 0 ? dash("") : <span className="flex flex-wrap gap-1">{resource.tags.map((tag) => <span key={tag} className="rounded-full bg-muted px-2 py-0.5 text-[0.6875rem] text-foreground">{tag}</span>)}</span>}
            </InfoRow>
          </dl>
        </Panel>

        <div className="flex min-w-0 flex-col gap-3">
          <Panel title={`${kindLabel} Details`} className="min-w-0 p-4">
            {attributes.length === 0
              ? <p className="py-3 text-[0.75rem] text-muted-foreground">No {kindLabel.toLowerCase()}-specific details recorded.</p>
              : <dl className="mt-1">{attributes.map(([key, value]) => <InfoRow key={key} label={attributeLabel(key)}>{formatAttribute(value)}</InfoRow>)}</dl>}
          </Panel>

          <Panel title="Inventory Record" className="min-w-0 p-4">
            <dl className="mt-1">
              <InfoRow label="Added by">{RESOURCE_SOURCE_LABEL[resource.source]}</InfoRow>
              <InfoRow label="Last seen">{resource.lastSeenAt ? `${lastSeenLabel(resource.lastSeenAt, now)} (${dateFormat.format(new Date(resource.lastSeenAt))})` : dash("")}</InfoRow>
              <InfoRow label="External ID"><span className="font-mono text-[0.6875rem]">{dash(resource.externalId)}</span></InfoRow>
              <InfoRow label="Created">{dateFormat.format(new Date(resource.createdAt))}</InfoRow>
              <InfoRow label="Last updated">{dateFormat.format(new Date(resource.updatedAt))}</InfoRow>
            </dl>
          </Panel>
        </div>
      </section>

      <ResourceMonitoring resource={resource} />

      <section className="grid items-start gap-3 xl:grid-cols-[1.2fr_1fr]">
        <AgentPanel resource={resource} onInstall={() => setInstallOpen(true)} />

        <Panel title={site ? `Also at ${site.code}` : "Also at this site"} className="min-w-0 p-4">
          {siblingsQuery.isPending
            ? <p className="py-3 text-[0.75rem] text-muted-foreground">Loading…</p>
            : siblings.length === 0
              ? <p className="py-3 text-[0.75rem] text-muted-foreground">Nothing else at this site yet.</p>
              : (
                <ul className="mt-1 divide-y divide-border/70">
                  {siblings.slice(0, 8).map((other) => {
                    const OtherIcon = RESOURCE_KIND_ICON[other.kind];
                    return (
                      <li key={other.id}>
                        <Link href={resourceDetailPath(other.id)} className="flex items-center gap-2 py-2 text-[0.75rem] hover:text-primary">
                          <OtherIcon size={14} className="shrink-0 text-muted-foreground" aria-hidden="true" />
                          <span className="min-w-0 flex-1 truncate font-medium">{other.name}</span>
                          <ResourceStatusBadge status={other.status} />
                        </Link>
                      </li>
                    );
                  })}
                  {siblings.length > 8 && site && <li className="pt-2 text-[0.75rem]"><Link href={siteDetailPath(site.id)} className="font-semibold text-primary hover:underline">View all {siblings.length + 1} at {site.code}</Link></li>}
                </ul>
              )}
        </Panel>
      </section>

      {resource.kind === "server" && <InstallAgentDialog open={installOpen} onOpenChange={setInstallOpen} siteId={resource.siteId} attachResourceId={resource.id} />}

      <ResourceFormDialog
        open={editOpen}
        onOpenChange={setEditOpen}
        resource={resource}
        onSaved={(saved, mode) => {
          if (mode === "deleted") router.push(list ? list.href : site ? siteDetailPath(site.id) : "/infrastructure/server-sites");
          else showNotice(`${saved.name} updated.`);
        }}
      />

      {notice && <div role="status" className="fixed bottom-4 right-4 z-[1100] rounded-lg border border-border bg-card px-3 py-2 text-[0.75rem] text-foreground shadow-lg">{notice}</div>}
    </div>
  );
}
