import { api } from "@/lib/api";

/** Timeline row from `GET /api/incidents/{id}`. */
export type ApiIncidentTimelineEntry = {
  id: string;
  at: string;
  type: string;
  author: string;
  text: string;
};

/** JSON shape from incidents API (`publicIncident`). */
export type ApiIncident = {
  id: string;
  title: string;
  severity: "SEV1" | "SEV2" | "SEV3" | "SEV4";
  status: "Investigating" | "Identified" | "Monitoring" | "Resolved";
  commander: string;
  assignee: string;
  team: string;
  impact: string;
  rootCause: string;
  affectedServices: string[];
  affectedHosts: string[];
  tags: string[];
  linkedAlertIds: string[];
  startedAt: string;
  acknowledgedAt: string | null;
  resolvedAt: string | null;
  timeline?: ApiIncidentTimelineEntry[];
  createdAt: string;
  updatedAt: string;
};

export type CreateIncidentBody = {
  title: string;
  severity: ApiIncident["severity"];
  status?: ApiIncident["status"];
  commander?: string;
  assignee?: string | null;
  team?: string;
  impact?: string;
  rootCause?: string;
  affectedServices?: string[];
  affectedHosts?: string[];
  tags?: string[];
  linkedAlertIds?: string[];
};

export type PatchIncidentBody = {
  title?: string;
  severity?: ApiIncident["severity"];
  status?: ApiIncident["status"];
  commander?: string;
  assignee?: string | null;
  team?: string;
  impact?: string;
  rootCause?: string;
};

export async function listIncidents(): Promise<ApiIncident[]> {
  const { data } = await api.get<ApiIncident[]>("/api/incidents");
  return data;
}

export async function getIncident(id: string): Promise<ApiIncident> {
  const { data } = await api.get<ApiIncident>(`/api/incidents/${encodeURIComponent(id)}`);
  return data;
}

export async function createIncident(body: CreateIncidentBody): Promise<ApiIncident> {
  const { data } = await api.post<ApiIncident>("/api/incidents", body);
  return data;
}

export async function patchIncident(id: string, body: PatchIncidentBody): Promise<ApiIncident> {
  const { data } = await api.patch<ApiIncident>(`/api/incidents/${encodeURIComponent(id)}`, body);
  return data;
}
