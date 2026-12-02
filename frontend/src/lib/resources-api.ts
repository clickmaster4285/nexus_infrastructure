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

/** Statuses a person may pick when adding by hand (`pending` is for discovery only). */
export const MANUAL_RESOURCE_STATUSES = ["online", "degraded", "offline", "maintenance"] as const satisfies readonly ResourceStatus[];

/** `POST /api/resources` body. `source` is always `manual` server-side. */
export type CreateResourceInput = {
  siteId: string;
  kind: ResourceKind;
  name: string;
  hostname?: string;
  ip?: string;
  publicIp?: string;
  vendor?: string;
  model?: string;
  environment?: string;
  tags?: string[];
  status?: (typeof MANUAL_RESOURCE_STATUSES)[number];
  externalId?: string;
  attributes?: Record<string, unknown>;
};

export async function createResource(input: CreateResourceInput): Promise<Resource> {
  const { data } = await api.post<Resource>("/api/resources", input);
  return data;
}

/**
 * `PATCH /api/resources/:id` body: omitted fields keep their value. For `ip`,
 * `publicIp` and `externalId` an empty string clears the value. `attributes`
 * replaces the whole object. `status` can't be set back to `pending`.
 */
export type UpdateResourceInput = Partial<CreateResourceInput>;

export async function updateResource(id: string, input: UpdateResourceInput): Promise<Resource> {
  const { data } = await api.patch<Resource>(`/api/resources/${encodeURIComponent(id)}`, input);
  return data;
}

/** Soft delete: the resource disappears from lists and its detail page 404s. */
export async function deleteResource(id: string): Promise<void> {
  await api.delete(`/api/resources/${encodeURIComponent(id)}`);
}
