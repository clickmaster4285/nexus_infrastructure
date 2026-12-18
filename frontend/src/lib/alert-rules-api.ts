import { api } from "@/lib/api";

/** JSON shape from `/api/alert-rules` (backend `publicAlertRule`). */
export type ApiAlertRule = {
  id: string;
  name: string;
  description: string;
  resourceId: string;
  metricName: string;
  operator: string;
  threshold: number;
  durationSeconds: number | null;
  severity: "critical" | "warning" | "info";
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
};

export type CreateAlertRuleInput = {
  name: string;
  description?: string;
  resourceId: string;
  metricName: string;
  operator?: string;
  threshold: number;
  durationSeconds?: number | null;
  severity?: string;
  enabled?: boolean;
};

export type PatchAlertRuleInput = {
  name?: string;
  description?: string;
  resourceId?: string;
  metricName?: string;
  operator?: string;
  threshold?: number;
  durationSeconds?: number | null;
  severity?: string;
  enabled?: boolean;
};

export async function listAlertRules(): Promise<ApiAlertRule[]> {
  const { data } = await api.get<ApiAlertRule[]>("/api/alert-rules");
  return data;
}

export async function createAlertRule(input: CreateAlertRuleInput): Promise<ApiAlertRule> {
  const { data } = await api.post<ApiAlertRule>("/api/alert-rules", input);
  return data;
}

export async function patchAlertRule(id: string, input: PatchAlertRuleInput): Promise<ApiAlertRule> {
  const { data } = await api.patch<ApiAlertRule>(`/api/alert-rules/${encodeURIComponent(id)}`, input);
  return data;
}

export async function deleteAlertRule(id: string): Promise<void> {
  await api.delete(`/api/alert-rules/${encodeURIComponent(id)}`);
}
