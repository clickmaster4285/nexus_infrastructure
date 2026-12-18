/** Status vocabulary for the NOC live map: Online / Warning / Critical. */
export type NocMapStatus = "online" | "warning" | "critical";

/** Marker palette - green, orange and red, aligned with the NEXUS status tones. */
export const NOC_MAP_STATUS_COLOR: Record<NocMapStatus, string> = {
  online: "oklch(0.7227 0.192 149.58)",
  warning: "oklch(0.7686 0.1647 70.08)",
  critical: "oklch(0.6368 0.2078 25.33)",
};

export const NOC_MAP_STATUS_LABEL: Record<NocMapStatus, string> = {
  online: "Online",
  warning: "Warning",
  critical: "Critical",
};

/** A single monitored server placed inside a data center. */
export interface NocMapServer {
  hostname: string;
  ip: string;
  role: string;
  os: string;
  status: NocMapStatus;
  cpu: number;
  memory: number;
  uptime: string;
  lastCheck: string;
}

/** A monitored data center with the servers it hosts. */
export interface NocMapSite {
  id: string;
  code: string;
  city: string;
  country: string;
  region: string;
  provider: string;
  facility: string;
  lat: number;
  lng: number;
  status: NocMapStatus;
  health: number;
  throughput: string;
  alerts: number;
  uptime: string;
  lastCheck: string;
  servers: NocMapServer[];
}

/**
 * Empty — Server Sites / All Servers use `/api/sites` and `/api/resources`.
 * NOC / Global Health maps still import this; wire them to `siteToMapSite`
 * when those pages leave mocks.
 */
export const nocMapSites: NocMapSite[] = [];

export const nocMapSiteCounts = nocMapSites.reduce<Record<NocMapStatus, number>>((counts, site) => {
  counts[site.status] += 1;
  return counts;
}, { online: 0, warning: 0, critical: 0 });

export const nocMapServerCounts = nocMapSites.reduce<Record<NocMapStatus, number>>((counts, site) => {
  site.servers.forEach((server) => {
    counts[server.status] += 1;
  });
  return counts;
}, { online: 0, warning: 0, critical: 0 });

export const nocMapServerTotal = nocMapSites.reduce((total, site) => total + site.servers.length, 0);
