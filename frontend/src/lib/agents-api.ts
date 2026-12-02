import { api } from "@/lib/api";

export type EnrollmentTokenState = "active" | "expired" | "revoked" | "used";

/** Backend `publicEnrollmentToken`. The secret is never part of it. */
export type EnrollmentToken = {
  id: string;
  siteId: string;
  label: string;
  resourceId: string | null;
  expiresAt: string;
  revokedAt: string | null;
  uses: number;
  createdAt: string;
  state: EnrollmentTokenState;
};

/** Returned once, on create. `token` is the raw secret. */
export type CreatedEnrollmentToken = EnrollmentToken & { token: string };

/** Backend `publicAgent`. */
export type AgentInfo = {
  id: string;
  resourceId: string;
  machineId: string;
  version: string;
  enrolledAt: string;
  lastSeenAt: string | null;
};

export type MetricSeries = {
  name: string;
  device: string;
  /** `[ISO timestamp, value]` */
  points: [string, number][];
};

export type MetricsResponse = {
  source: "raw" | "1m" | "1h";
  stepSeconds: number;
  series: MetricSeries[];
};

export type LatestMetric = {
  name: string;
  device: string;
  value: number;
  time: string;
};

export type CreateEnrollmentTokenInput = {
  label?: string;
  /** 1 to 168; the server defaults to 24. */
  expiresInHours?: number;
  /** Attach the agent to this existing manual server instead of creating one. */
  resourceId?: string;
};

export async function listEnrollmentTokens(siteId: string): Promise<EnrollmentToken[]> {
  const { data } = await api.get<EnrollmentToken[]>(`/api/sites/${encodeURIComponent(siteId)}/enrollment-tokens`);
  return data;
}

export async function createEnrollmentToken(siteId: string, input: CreateEnrollmentTokenInput = {}): Promise<CreatedEnrollmentToken> {
  const { data } = await api.post<CreatedEnrollmentToken>(`/api/sites/${encodeURIComponent(siteId)}/enrollment-tokens`, input);
  return data;
}

export async function revokeEnrollmentToken(id: string): Promise<void> {
  await api.delete(`/api/enrollment-tokens/${encodeURIComponent(id)}`);
}

/** 404 when the resource has no live agent. */
export async function getResourceAgent(resourceId: string): Promise<AgentInfo> {
  const { data } = await api.get<AgentInfo>(`/api/resources/${encodeURIComponent(resourceId)}/agent`);
  return data;
}

export async function revokeResourceAgent(resourceId: string): Promise<void> {
  await api.delete(`/api/resources/${encodeURIComponent(resourceId)}/agent`);
}

export async function getResourceMetrics(
  resourceId: string,
  params: { names: string[]; from: string; to: string },
): Promise<MetricsResponse> {
  const { data } = await api.get<MetricsResponse>(`/api/resources/${encodeURIComponent(resourceId)}/metrics`, {
    params: { names: params.names.join(","), from: params.from, to: params.to },
  });
  return data;
}

export async function getLatestMetrics(resourceId: string): Promise<LatestMetric[]> {
  const { data } = await api.get<{ values: LatestMetric[] }>(`/api/resources/${encodeURIComponent(resourceId)}/metrics/latest`);
  return data.values;
}
