/**
 * Incident domain types + shared constants for the Incidents UI.
 *
 * Live data comes from `/api/incidents` via `useIncidents`. The old 30-row
 * seed store (and mock ALT-* linked alerts) were cleared once that swap
 * landed. Other mock pages that still call `readIncidentStore` /
 * `incidentStoreSnapshot` see an empty list until they move to the API.
 */

export type IncidentSeverity = "SEV1" | "SEV2" | "SEV3" | "SEV4";
export type IncidentStatus = "Investigating" | "Identified" | "Monitoring" | "Resolved";
export type TimelineEntryType = "created" | "acknowledged" | "update" | "escalated" | "resolved";
export type PostmortemStatus = "None" | "Draft" | "Published";

export interface IncidentTimelineEntry {
  id: string;
  /** ISO 8601 timestamp. */
  at: string;
  epochMs: number;
  type: TimelineEntryType;
  author: string;
  text: string;
}

export interface ActionItem {
  id: string;
  text: string;
  owner: string;
  /** ISO date (yyyy-mm-dd) or display string for due date. */
  due: string;
  done: boolean;
}

export interface Postmortem {
  status: PostmortemStatus;
  summary: string;
  rootCause: string;
  impact: string;
  actionItems: ActionItem[];
}

export interface Incident {
  id: string;
  title: string;
  severity: IncidentSeverity;
  status: IncidentStatus;
  commander: string;
  assignee: string | null;
  team: string;
  affectedServices: string[];
  affectedHosts: string[];
  linkedAlertIds: string[];
  /** One-line customer/business impact, e.g. "Payments degraded for ~12% users". */
  impact: string;
  startedAt: string;
  acknowledgedAt: string | null;
  resolvedAt: string | null;
  rootCause: string;
  timeline: IncidentTimelineEntry[];
  postmortem: Postmortem;
  tags: string[];
}

/* ---------------------------------- people --------------------------------- */

export const CURRENT_USER_NAME = "Ayesha Khan";
export const CURRENT_USER_EMAIL = "ayesha@nexus.io";

export const INCIDENT_PEOPLE = ["Ayesha Khan", "Marcus Lee", "Priya Nair", "Tom Becker", "Sara Iqbal", "Daniel Roth", "Nina Park", "Omar Farooq"] as const;

export const INCIDENT_TEAMS = ["SRE", "Platform", "Backend", "Database", "Network Ops"] as const;

/** Service → canonical hosts (hosts match other ops mocks). */
export const SERVICE_HOSTS: Record<string, string[]> = {
  "api-server": ["api-server-01", "api-server-02"],
  "web-app": ["web-app-01", "web-02"],
  "database": ["db-01"],
  "cache": ["cache-01"],
  "edge-proxy": ["edge-01"],
  "scheduler": ["worker-01"],
  "payment": ["pay-01"],
  "storage": ["storage-01"],
  "app-server": ["app-server-02"],
};

export const INCIDENT_SERVICES = Object.keys(SERVICE_HOSTS);

const MIN = 60_000;

/* ---------------------------------- store --------------------------------- */

let store: Incident[] = [];
let declaredCount = 0;

const cloneIncident = (incident: Incident): Incident => ({
  ...incident,
  affectedServices: [...incident.affectedServices],
  affectedHosts: [...incident.affectedHosts],
  linkedAlertIds: [...incident.linkedAlertIds],
  tags: [...incident.tags],
  timeline: incident.timeline.map((entry) => ({ ...entry })),
  postmortem: { ...incident.postmortem, actionItems: incident.postmortem.actionItems.map((item) => ({ ...item })) },
});

/** Snapshot of the module store for leftover mock pages (always empty after API swap). */
export function readIncidentStore(): Incident[] {
  return store.map(cloneIncident);
}

/** @deprecated Incidents page uses the API; kept for older mock call sites. */
export function fetchIncidents(): Promise<Incident[]> {
  return Promise.resolve(readIncidentStore());
}

/** Timeline entry factory used by leftover mock actions. */
export function makeTimelineEntry(type: TimelineEntryType, author: string, text: string): IncidentTimelineEntry {
  const now = Date.now();
  return { id: `tl-${now}-${Math.random().toString(36).slice(2, 7)}`, at: new Date(now).toISOString(), epochMs: now, type, author, text };
}

/** Prepend a declared incident to the leftover mock store. */
export function appendIncidentToStore(incident: Incident): void {
  store = [incident, ...store];
}

/** Low-level store mutation used by leftover mock actions. */
export function mutateIncidents(ids: string[], patch: (incident: Incident) => Partial<Incident> | null, entries: (incident: Incident) => IncidentTimelineEntry[]): void {
  store = store.map((incident) => {
    if (!ids.includes(incident.id)) return incident;
    const partial = patch(incident);
    if (!partial) return incident;
    return { ...incident, ...partial, timeline: [...incident.timeline, ...entries(incident)] };
  });
}

export interface DeclareIncidentInput {
  title: string;
  severity: IncidentSeverity;
  services: string[];
  hosts: string[];
  impactSummary: string;
  commander: string;
  team: string;
  assignee: string | null;
  linkedAlertIds: string[];
  notifyChannels: string[];
  statusUpdate: string;
  tags: string[];
}

export function nextIncidentId(): string {
  const highest = store.reduce((max, incident) => {
    const value = Number.parseInt(incident.id.replace("INC-", ""), 10);
    return Number.isFinite(value) ? Math.max(max, value) : max;
  }, 1000);
  declaredCount += 1;
  return `INC-${highest + declaredCount}`;
}

export interface IncidentsSnapshot {
  open: number;
  criticalOpen: number;
  acknowledgedOpen: number;
  mttaMinutes: number | null;
  mttrMinutes: number | null;
  resolved30d: number;
}

/** Derived figures for NOC / overview mocks — empty until those pages use the API. */
export function incidentStoreSnapshot(): IncidentsSnapshot {
  const list = store;
  const openList = list.filter(isOpenIncident);
  const ackedOpen = openList.filter((incident) => incident.acknowledgedAt != null).length;
  const ackDeltas = list
    .filter((incident) => incident.acknowledgedAt != null)
    .map((incident) => (Date.parse(incident.acknowledgedAt as string) - Date.parse(incident.startedAt)) / MIN);
  const resolveDeltas = list
    .filter((incident): incident is Incident & { resolvedAt: string } => incident.resolvedAt != null)
    .map((incident) => (Date.parse(incident.resolvedAt) - Date.parse(incident.startedAt)) / MIN);
  const thirtyDaysAgo = Date.now() - 30 * 24 * 60 * MIN;
  return {
    open: openList.length,
    criticalOpen: openList.filter((incident) => incident.severity === "SEV1" || incident.severity === "SEV2").length,
    acknowledgedOpen: ackedOpen,
    mttaMinutes: ackDeltas.length ? Math.round(ackDeltas.reduce((sum, value) => sum + value, 0) / ackDeltas.length) : null,
    mttrMinutes: resolveDeltas.length ? Math.round(resolveDeltas.reduce((sum, value) => sum + value, 0) / resolveDeltas.length) : null,
    resolved30d: list.filter((incident) => incident.resolvedAt != null && Date.parse(incident.resolvedAt) >= thirtyDaysAgo).length,
  };
}

/* ------------------------------ derivations ------------------------------- */

export const SEVERITY_ORDER: IncidentSeverity[] = ["SEV1", "SEV2", "SEV3", "SEV4"];
export const STATUS_ORDER: IncidentStatus[] = ["Investigating", "Identified", "Monitoring", "Resolved"];

export function isOpenIncident(incident: Pick<Incident, "status">): boolean {
  return incident.status !== "Resolved";
}

export function severityRank(severity: IncidentSeverity): number {
  return SEVERITY_ORDER.indexOf(severity);
}

export function statusRank(status: IncidentStatus): number {
  return STATUS_ORDER.indexOf(status);
}

export type StatusFilter = IncidentStatus | "Open" | "All";

export interface TrendBucket {
  key: string;
  label: string;
  SEV1: number;
  SEV2: number;
  SEV3: number;
  SEV4: number;
}

export type TrendRange = "7D" | "30D" | "90D";

export function trendBuckets(incidents: Incident[], range: TrendRange, nowMs = Date.now()): TrendBucket[] {
  const dayMs = 24 * 60 * MIN;
  const days = range === "7D" ? 7 : range === "30D" ? 30 : 90;
  const bucketMs = range === "90D" ? 3 * dayMs : dayMs;
  const bucketCount = Math.ceil(days / (bucketMs / dayMs));
  const buckets: TrendBucket[] = [];
  for (let index = bucketCount - 1; index >= 0; index -= 1) {
    const end = nowMs - index * bucketMs;
    const start = end - bucketMs;
    const date = new Date(start);
    buckets.push({
      key: `${start}`,
      label: range === "7D"
        ? date.toLocaleDateString(undefined, { weekday: "short" })
        : date.toLocaleDateString(undefined, { month: "short", day: "numeric" }),
      SEV1: 0, SEV2: 0, SEV3: 0, SEV4: 0,
    });
  }
  for (const incident of incidents) {
    const time = Date.parse(incident.startedAt);
    if (time > nowMs) continue;
    if (nowMs - time >= days * dayMs) continue;
    const slotFromNow = Math.floor((nowMs - time) / bucketMs);
    const index = buckets.length - 1 - slotFromNow;
    if (index < 0 || index >= buckets.length) continue;
    buckets[index][incident.severity] += 1;
  }
  return buckets;
}

export function durationMinutes(incident: Incident, nowMs = Date.now()): number {
  const end = incident.resolvedAt ? Date.parse(incident.resolvedAt) : nowMs;
  return Math.max(0, Math.round((end - Date.parse(incident.startedAt)) / MIN));
}

export function formatMinutes(totalMinutes: number): string {
  const minutes = Math.max(0, Math.round(totalMinutes));
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours < 24) return rest ? `${hours}h ${rest}m` : `${hours}h`;
  const days = Math.floor(hours / 24);
  const remHours = hours % 24;
  return remHours ? `${days}d ${remHours}h` : `${days}d`;
}

/** @deprecated Mock alert join removed — Incidents UI shows `linkedAlertIds` from the API. */
export function linkedAlerts(_incident: Incident): never[] {
  return [];
}

export const ON_CALL = {
  primary: { name: "Marcus Lee", role: "Platform · Primary", since: "09:00", nextShift: "Mon 09:00 · Nina Park" },
  secondary: { name: "Priya Nair", role: "Backend · Secondary", since: "09:00", nextShift: "Mon 09:00 · Omar Farooq" },
} as const;

export type IncidentRestoreSnapshot = Pick<Incident, "id" | "status" | "acknowledgedAt" | "resolvedAt" | "assignee" | "severity">;

export function snapshotOf(incident: Incident): IncidentRestoreSnapshot {
  return { id: incident.id, status: incident.status, acknowledgedAt: incident.acknowledgedAt, resolvedAt: incident.resolvedAt, assignee: incident.assignee, severity: incident.severity };
}
