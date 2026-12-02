import type { Site, SiteStatus } from "@/lib/sites-api";
import type { NocMapSite, NocMapStatus } from "@/mocks/noc-map";

export const SITE_STATUS_LABEL: Record<SiteStatus, string> = {
  healthy: "Healthy",
  degraded: "Degraded",
  offline: "Offline",
  maintenance: "Maintenance",
};

export const SITE_STATUS_COLOR: Record<SiteStatus, string> = {
  healthy: "oklch(0.6907 0.1499 159.66)",
  degraded: "oklch(0.7686 0.1647 70.08)",
  offline: "oklch(0.6368 0.2078 25.33)",
  maintenance: "oklch(0.6231 0.188 259.81)",
};

/** Worst first – used to pick one status for a group of sites. */
const SEVERITY: SiteStatus[] = ["offline", "degraded", "maintenance", "healthy"];

export function worstSiteStatus(statuses: SiteStatus[]): SiteStatus {
  return SEVERITY.find((status) => statuses.includes(status)) ?? "healthy";
}

export function countSitesByStatus(sites: Site[]): Record<SiteStatus, number> {
  const counts: Record<SiteStatus, number> = { healthy: 0, degraded: 0, offline: 0, maintenance: 0 };
  for (const site of sites) counts[site.status] += 1;
  return counts;
}

export type SiteCountryGroup = { code: string; name: string; count: number; status: SiteStatus };

/** One row per country, most sites first, then by name. */
export function groupSitesByCountry(sites: Site[]): SiteCountryGroup[] {
  const groups = new Map<string, { code: string; name: string; statuses: SiteStatus[] }>();
  for (const site of sites) {
    const key = site.countryCode || site.country || "—";
    const group = groups.get(key) ?? { code: site.countryCode, name: site.country || site.countryCode || "Unknown", statuses: [] };
    group.statuses.push(site.status);
    groups.set(key, group);
  }
  return [...groups.values()]
    .map((group) => ({ code: group.code, name: group.name, count: group.statuses.length, status: worstSiteStatus(group.statuses) }))
    .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
}

export function percentOf(part: number, total: number): string {
  return total === 0 ? "0%" : `${((part / total) * 100).toFixed(1)}%`;
}

const MAP_STATUS: Record<SiteStatus, NocMapStatus> = {
  healthy: "online",
  maintenance: "warning",
  degraded: "warning",
  offline: "critical",
};

/** Adapts an API site to the NOC map marker model. Metric fields stay "—" until live metrics exist. */
export function siteToMapSite(site: Site): NocMapSite {
  return {
    id: site.id,
    code: site.code,
    city: site.city || site.name,
    country: site.country,
    region: site.country,
    provider: "—",
    facility: site.name,
    lat: site.lat,
    lng: site.lng,
    status: MAP_STATUS[site.status],
    health: 0,
    throughput: "—",
    alerts: 0,
    uptime: "—",
    lastCheck: "—",
    servers: [],
  };
}

/** Route of the Site Detail page. */
export function siteDetailPath(siteId: string): string {
  return `/infrastructure/server-sites/${encodeURIComponent(siteId)}`;
}
