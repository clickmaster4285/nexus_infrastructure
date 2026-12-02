import type { Resource, ResourceKind, ResourceSource, ResourceStatus } from "@/lib/resources-api";

export const RESOURCE_KIND_LABEL: Record<ResourceKind, string> = {
  server: "Server",
  network: "Network",
  iot: "IoT",
  storage: "Storage",
  other: "Other",
};

export const RESOURCE_STATUS_LABEL: Record<ResourceStatus, string> = {
  online: "Online",
  degraded: "Degraded",
  offline: "Offline",
  maintenance: "Maintenance",
  pending: "Pending approval",
};

/** Same palette as SITE_STATUS_COLOR so a site and its resources read alike. */
export const RESOURCE_STATUS_COLOR: Record<ResourceStatus, string> = {
  online: "oklch(0.6907 0.1499 159.66)",
  degraded: "oklch(0.7686 0.1647 70.08)",
  offline: "oklch(0.6368 0.2078 25.33)",
  maintenance: "oklch(0.6231 0.188 259.81)",
  pending: "oklch(0.6268 0.0442 257.4)",
};

export const RESOURCE_SOURCE_LABEL: Record<ResourceSource, string> = {
  manual: "Manual",
  agent: "Agent",
  discovery: "Discovered",
  cloud: "Cloud",
};

export function countResourcesBy<K extends "kind" | "status">(resources: Resource[], field: K): Record<Resource[K], number> {
  const counts = {} as Record<Resource[K], number>;
  for (const resource of resources) counts[resource[field]] = (counts[resource[field]] ?? 0) + 1;
  return counts;
}

/** siteId → number of live resources. */
export function countResourcesBySite(resources: Resource[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const resource of resources) counts.set(resource.siteId, (counts.get(resource.siteId) ?? 0) + 1);
  return counts;
}

function attr(resource: Resource, key: string): string {
  const value = resource.attributes[key];
  return typeof value === "string" || typeof value === "number" ? `${value}` : "";
}

/** One short kind-specific line: OS for servers, device type for everything else. */
export function resourceDetail(resource: Resource): string {
  if (resource.kind === "server") return attr(resource, "os");
  const type = attr(resource, "deviceType");
  if (!type) return "";
  // Short codes are acronyms (ups → UPS, pdu → PDU); others become sentence case.
  if (type.length <= 3) return type.toUpperCase();
  return type.replaceAll("-", " ").replace(/^\w/, (c) => c.toUpperCase());
}

export function resourceAttr(resource: Resource, key: string): string {
  return attr(resource, key);
}

/** "2 min ago" style label. `now` is passed in so callers control when time is read. */
export function lastSeenLabel(lastSeenAt: string | null, now: number): string {
  if (!lastSeenAt) return "—";
  const minutes = Math.max(0, Math.round((now - new Date(lastSeenAt).getTime()) / 60000));
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 48) return `${hours} h ago`;
  return `${Math.round(hours / 24)} d ago`;
}

/** Case-insensitive match on name, hostname, IPs, vendor/model and tags. */
export function resourceMatches(resource: Resource, term: string): boolean {
  const q = term.trim().toLowerCase();
  if (!q) return true;
  return [resource.name, resource.hostname, resource.ip, resource.publicIp, resource.vendor, resource.model, ...resource.tags]
    .some((value) => value?.toLowerCase().includes(q));
}

/** Route of the Resource Detail page (every kind: server, network, IoT, …). */
export function resourceDetailPath(resourceId: string): string {
  return `/infrastructure/resources/${encodeURIComponent(resourceId)}`;
}

/** Known attribute keys with a nicer label than the generic split. */
const ATTRIBUTE_LABEL: Record<string, string> = {
  os: "Operating system",
  deviceType: "Device type",
  capacityTB: "Capacity (TB)",
  capacityVA: "Capacity (VA)",
};

/** "deviceType" → "Device type"; unknown keys are split on camelCase / _ / -. */
export function attributeLabel(key: string): string {
  if (ATTRIBUTE_LABEL[key]) return ATTRIBUTE_LABEL[key];
  const words = key.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/[_-]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}
