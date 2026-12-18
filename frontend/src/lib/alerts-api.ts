import { api } from "@/lib/api";

/** JSON shape from `GET /api/alerts` (backend `publicAlert`). */
export type ApiAlert = {
  id: string;
  ruleId: string;
  ruleName: string;
  resourceId: string;
  host: string;
  status: "firing" | "acknowledged" | "silenced" | "resolved";
  severity: "critical" | "warning" | "info";
  metricName: string;
  threshold: number;
  value: number;
  openedAt: string;
  acknowledgedAt: string | null;
  acknowledgedBy: string;
  assignee: string;
  silencedUntil: string | null;
  resolvedAt: string | null;
  resolvedBy: string;
  updatedAt: string;
};

export async function listAlerts(): Promise<ApiAlert[]> {
  const { data } = await api.get<ApiAlert[]>("/api/alerts");
  return data;
}

export async function acknowledgeAlert(id: string): Promise<ApiAlert> {
  const { data } = await api.post<ApiAlert>(`/api/alerts/${encodeURIComponent(id)}/acknowledge`);
  return data;
}

export async function resolveAlert(id: string): Promise<ApiAlert> {
  const { data } = await api.post<ApiAlert>(`/api/alerts/${encodeURIComponent(id)}/resolve`);
  return data;
}

export async function assignAlert(id: string, assignee: string | null): Promise<ApiAlert> {
  const { data } = await api.post<ApiAlert>(`/api/alerts/${encodeURIComponent(id)}/assign`, { assignee });
  return data;
}

export async function silenceAlert(id: string, hours: number): Promise<ApiAlert> {
  const { data } = await api.post<ApiAlert>(`/api/alerts/${encodeURIComponent(id)}/silence`, { hours });
  return data;
}
