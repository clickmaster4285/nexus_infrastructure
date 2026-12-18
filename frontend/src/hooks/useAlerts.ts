"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  acknowledgeAlert,
  assignAlert,
  listAlerts,
  resolveAlert,
  silenceAlert,
  type ApiAlert,
} from "@/lib/alerts-api";
import { ALERT_ASSIGNEES, type Alert, type AlertSeverity, type AlertStatus, type AlertTimelineEntry } from "@/mocks/alerts";

export type AlertsStatus = "loading" | "error" | "success";

export type AlertRangeKey = "1h" | "6h" | "24h" | "7d";

export interface AlertsFilters {
  /** Tab key: "all" shows every status. */
  status: AlertStatus | "all";
  severity: AlertSeverity[];
  host: string;
  query: string;
  range: AlertRangeKey;
}

export const DEFAULT_ALERTS_FILTERS: AlertsFilters = { status: "all", severity: [], host: "all", query: "", range: "7d" };

const RANGE_MS: Record<AlertRangeKey, number> = {
  "1h": 60 * 60 * 1000,
  "6h": 6 * 60 * 60 * 1000,
  "24h": 24 * 60 * 60 * 1000,
  "7d": 7 * 24 * 60 * 60 * 1000,
};

/** Shown in local-only timeline notes until a notes API exists. */
export const CURRENT_USER = "you@nexus.io";

export interface UseAlertsResult {
  /** Alerts matching the filters, newest first. */
  alerts: Alert[];
  /** Unfiltered list — KPIs/trends/tab counts derive from this. */
  allAlerts: Alert[];
  status: AlertsStatus;
  /** Re-runs the fetch (used by the error state's Retry button). */
  reload: () => void;
  acknowledge: (ids: string[]) => void;
  resolve: (ids: string[]) => void;
  assign: (ids: string[], user: string | null) => void;
  silence: (ids: string[], hours: number) => void;
  addNote: (id: string, note: string) => void;
}

function unitForMetric(name: string): string {
  if (name.endsWith("_pct") || name === "cpu.max") return "%";
  if (name.endsWith("_bps")) return "bps";
  return "";
}

function mapApiAlert(a: ApiAlert): Alert {
  const epochMs = Date.parse(a.openedAt) || Date.now();
  const unit = unitForMetric(a.metricName);
  const valueLabel = unit === "%" ? `${a.value.toFixed(1)}${unit}` : String(a.value);
  const thresholdLabel = unit === "%" ? `${a.threshold}${unit}` : String(a.threshold);
  return {
    id: a.id,
    name: a.ruleName || a.metricName,
    message: `${a.metricName} is ${valueLabel} (threshold ${thresholdLabel})`,
    severity: a.severity,
    status: a.status,
    host: a.host || a.resourceId,
    service: a.metricName,
    source: "agent",
    ruleId: a.ruleId,
    ruleName: a.ruleName || a.metricName,
    threshold: a.threshold,
    unit,
    triggeredAt: a.openedAt,
    epochMs,
    acknowledgedAt: a.acknowledgedAt,
    acknowledgedBy: a.acknowledgedBy || null,
    assignee: a.assignee || null,
    silencedUntil: a.silencedUntil,
    resolvedAt: a.resolvedAt,
    resolvedBy: a.resolvedBy || null,
    occurrences: 1,
    eventId: "",
    runbook: "",
    metric: [],
    timeline: [
      {
        id: `tl-${a.id}-triggered`,
        at: a.openedAt,
        epochMs,
        kind: "triggered",
        label: "Triggered",
        detail: a.ruleName || a.metricName,
        user: null,
      },
    ],
  };
}

function entry(kind: AlertTimelineEntry["kind"], label: string, detail?: string, user?: string | null): AlertTimelineEntry {
  const now = Date.now();
  return { id: `tl-${now}-${Math.random().toString(36).slice(2, 7)}`, at: new Date(now).toISOString(), epochMs: now, kind, label, detail, user: user ?? null };
}

/**
 * Alerts page data from `GET /api/alerts`. Return shape matches the old mock
 * hook so the dashboard stays unchanged. Mock-only fields (runbook, metric
 * sparkline, rich timeline) stay empty/minimal until later pieces.
 *
 * Error state: `?alertsError=1` forces the first load to fail (Retry works).
 */
export function useAlerts(filters: AlertsFilters): UseAlertsResult {
  const [allAlerts, setAllAlerts] = useState<Alert[]>([]);
  const [status, setStatus] = useState<AlertsStatus>("loading");
  const attemptRef = useRef(0);

  const load = useCallback(() => {
    let cancelled = false;
    setStatus("loading");
    const attempt = attemptRef.current;
    attemptRef.current += 1;

    const forcedError = typeof window !== "undefined" && window.location.search.includes("alertsError=1");
    if (forcedError && attempt === 0) {
      setAllAlerts([]);
      setStatus("error");
      return () => {
        cancelled = true;
      };
    }

    void listAlerts()
      .then((rows) => {
        if (cancelled) return;
        setAllAlerts(rows.map(mapApiAlert));
        setStatus("success");
      })
      .catch(() => {
        if (cancelled) return;
        setAllAlerts([]);
        setStatus("error");
      });

    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => load(), [load]);

  const runAction = useCallback(async (ids: string[], action: (id: string) => Promise<unknown>) => {
    await Promise.all(ids.map((id) => action(id)));
    load();
  }, [load]);

  const acknowledge = useCallback((ids: string[]) => {
    void runAction(ids, acknowledgeAlert);
  }, [runAction]);

  const resolve = useCallback((ids: string[]) => {
    void runAction(ids, resolveAlert);
  }, [runAction]);

  const assign = useCallback((ids: string[], user: string | null) => {
    void runAction(ids, (id) => assignAlert(id, user));
  }, [runAction]);

  const silence = useCallback((ids: string[], hours: number) => {
    void runAction(ids, (id) => silenceAlert(id, hours));
  }, [runAction]);

  const addNote = useCallback((id: string, note: string) => {
    // No notes API yet — keep a local timeline entry for the drawer.
    setAllAlerts((current) =>
      current.map((alert) =>
        alert.id === id ? { ...alert, timeline: [...alert.timeline, entry("note", "Note added", note, CURRENT_USER)] } : alert,
      ),
    );
  }, []);

  const alerts = useMemo(() => {
    const tokens = filters.query.toLowerCase().split(/\s+/).filter(Boolean);
    const minMs = Date.now() - RANGE_MS[filters.range];
    return allAlerts.filter((alert) => {
      if (filters.status !== "all" && alert.status !== filters.status) return false;
      if (filters.severity.length > 0 && !filters.severity.includes(alert.severity)) return false;
      if (filters.host !== "all" && alert.host !== filters.host) return false;
      if (alert.epochMs < minMs) return false;
      if (tokens.length > 0) {
        const haystack = `${alert.id} ${alert.name} ${alert.message} ${alert.host} ${alert.service} ${alert.ruleName} ${alert.ruleId}`.toLowerCase();
        if (!tokens.every((token) => haystack.includes(token))) return false;
      }
      return true;
    });
  }, [allAlerts, filters.status, filters.severity, filters.host, filters.query, filters.range]);

  return { alerts, allAlerts, status, reload: load, acknowledge, resolve, assign, silence, addNote };
}

export { ALERT_ASSIGNEES };
