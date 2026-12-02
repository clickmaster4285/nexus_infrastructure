import { api } from "@/lib/api";

/** Mirror the Go `resources` CHECK constraints. */
export const RESOURCE_KINDS = ["server", "network", "iot", "storage", "other"] as const;
export type ResourceKind = (typeof RESOURCE_KINDS)[number];

export const RESOURCE_STATUSES = ["online", "degraded", "offline", "maintenance", "pending"] as const;
export type ResourceStatus = (typeof RESOURCE_STATUSES)[number];

export const RESOURCE_SOURCES = ["manual", "agent", "discovery", "cloud"] as const;
export type ResourceSource = (typeof RESOURCE_SOURCES)[number];

/** JSON shape returned by `GET /api/resources` (backend `publicResource`). */
export type Resource = {
  id: string;
  siteId: string;
  kind: ResourceKind;
  name: string;
  hostname: string;
  ip: string | null;
  publicIp: string | null;
  vendor: string;
  model: string;
  environment: string;
  tags: string[];
  /** `pending` = discovered, waiting for approval. */
  status: ResourceStatus;
  source: ResourceSource;
  /** Stable identity for de-duplication, e.g. `serial:…`, `mac:…`. */
  externalId: string | null;
  /** Kind-specific fields, e.g. server `{ os, provider, role }`, network `{ deviceType }`. */
  attributes: Record<string, unknown>;
  /** Last agent/collector report; null for manual-only resources. */
  lastSeenAt: string | null;
  createdAt: string;
  updatedAt: string;
};

export type ResourceFilters = {
  siteId?: string;
  kind?: ResourceKind;
};

export async function listResources(filters: ResourceFilters = {}): Promise<Resource[]> {
  const { data } = await api.get<Resource[]>("/api/resources", {
    params: { site_id: filters.siteId, kind: filters.kind },
  });
  return data;
}

export async function getResource(id: string): Promise<Resource> {
  const { data } = await api.get<Resource>(`/api/resources/${encodeURIComponent(id)}`);
  return data;
}
