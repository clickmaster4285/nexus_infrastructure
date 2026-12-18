/**
 * Alert domain types shared by the Alerts UI.
 *
 * Live data comes from `/api/alerts` via `useAlerts`. Seeded SAMPLE_ALERTS
 * were removed once that swap landed; leftover mock pages that still import
 * SAMPLE_ALERTS see an empty list until they move to the API too.
 */

export type AlertSeverity = "critical" | "warning" | "info";
export type AlertStatus = "firing" | "acknowledged" | "silenced" | "resolved";

export interface AlertTimelineEntry {
  id: string;
  /** ISO 8601 timestamp. */
  at: string;
  epochMs: number;
  kind: "triggered" | "notified" | "acknowledged" | "assigned" | "silenced" | "resolved" | "note";
  label: string;
  detail?: string;
  /** Actor email, or null for system-generated entries. */
  user?: string | null;
}

export interface AlertMetricPoint {
  epochMs: number;
  /** Short axis label, e.g. "14:05". */
  time: string;
  value: number;
}

export interface Alert {
  id: string;
  name: string;
  message: string;
  severity: AlertSeverity;
  status: AlertStatus;
  host: string;
  service: string;
  /** Monitoring source that fired the alert, e.g. "prometheus". */
  source: string;
  ruleId: string;
  ruleName: string;
  threshold: number;
  unit: string;
  /** ISO 8601 timestamp, relative to the current time. */
  triggeredAt: string;
  epochMs: number;
  acknowledgedAt: string | null;
  acknowledgedBy: string | null;
  assignee: string | null;
  silencedUntil: string | null;
  resolvedAt: string | null;
  resolvedBy: string | null;
  /** Number of raw occurrences grouped into this alert. */
  occurrences: number;
  /** Linked Event Explorer record. */
  eventId: string;
  /** Runbook slug, linked under /operations/runbooks. */
  runbook: string;
  /** Small metric snapshot for the detail drawer (last ~2h, 5min step). */
  metric: AlertMetricPoint[];
  timeline: AlertTimelineEntry[];
}

/** Assign menu options until a directory API exists. */
export const ALERT_ASSIGNEES = ["sre@nexus.io", "ops@nexus.io", "dba@nexus.io", "netops@nexus.io"] as const;

/** Empty — Alerts page uses the API. Kept so older mock pages still typecheck. */
export const SAMPLE_ALERTS: Alert[] = [];

/** Empty — host filter options are derived from live alerts in `useAlerts`. */
export const ALERT_HOSTS: string[] = [];
