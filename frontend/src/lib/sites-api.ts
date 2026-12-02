import { api } from "@/lib/api";

/** Mirrors the Go `sites.status` CHECK constraint. */
export const SITE_STATUSES = ["healthy", "degraded", "offline", "maintenance"] as const;
export type SiteStatus = (typeof SITE_STATUSES)[number];

/** JSON shape returned by `GET /api/sites` (backend `publicSite`). */
export type Site = {
  id: string;
  name: string;
  code: string;
  city: string;
  country: string;
  /** ISO 3166-1 alpha-2, upper-case (e.g. "US"). */
  countryCode: string;
  lat: number;
  lng: number;
  status: SiteStatus;
  createdAt: string;
  updatedAt: string;
};

export type CreateSiteInput = {
  name: string;
  code: string;
  lat: number;
  lng: number;
  city?: string;
  country?: string;
  countryCode?: string;
  status?: SiteStatus;
};

/** PATCH is partial: omitted fields keep their current value. */
export type UpdateSiteInput = Partial<CreateSiteInput>;

export async function listSites(): Promise<Site[]> {
  const { data } = await api.get<Site[]>("/api/sites");
  return data;
}

export async function getSite(id: string): Promise<Site> {
  const { data } = await api.get<Site>(`/api/sites/${encodeURIComponent(id)}`);
  return data;
}

export async function createSite(input: CreateSiteInput): Promise<Site> {
  const { data } = await api.post<Site>("/api/sites", input);
  return data;
}

export async function updateSite(id: string, input: UpdateSiteInput): Promise<Site> {
  const { data } = await api.patch<Site>(`/api/sites/${encodeURIComponent(id)}`, input);
  return data;
}

/** Soft delete: the site disappears from list/get, and its code can be reused. */
export async function deleteSite(id: string): Promise<void> {
  await api.delete(`/api/sites/${encodeURIComponent(id)}`);
}
