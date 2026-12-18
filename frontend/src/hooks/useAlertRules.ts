"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  createAlertRule,
  deleteAlertRule,
  listAlertRules,
  patchAlertRule,
  type ApiAlertRule,
} from "@/lib/alert-rules-api";
import { listResources, type Resource } from "@/lib/resources-api";
import {
  type AlertRule,
  type RuleCondition,
  type RuleSeverity,
  type RuleStatus,
  type RuleType,
  type TargetType,
} from "@/mocks/alertRules";
import { formatCondition } from "@/utils/formatCondition";

export type RuleTypeFilter = "all" | RuleType;

export interface RuleFilters {
  query: string;
  severity: RuleSeverity[];
  type: RuleTypeFilter;
  statusSelection: RuleStatus[];
  targetTypes: TargetType[];
  firedOnly: boolean;
}

export const DEFAULT_RULE_FILTERS: RuleFilters = {
  query: "",
  severity: [],
  type: "all",
  statusSelection: [],
  targetTypes: [],
  firedOnly: false,
};

export type RulesStatus = "loading" | "error" | "success";

export interface UseAlertRulesResult {
  rules: AlertRule[];
  allRules: AlertRule[];
  /** Resource names for the create/edit target picker (from `/api/resources`). */
  resourceTargets: string[];
  status: RulesStatus;
  reload: () => void;
  toggleRule: (id: string) => void;
  setRulesEnabled: (ids: string[], enabled: boolean) => void;
  muteRules: (ids: string[], hours: number) => void;
  unmuteRule: (id: string) => void;
  deleteRules: (ids: string[]) => void;
  duplicateRule: (id: string) => string | null;
  createRule: (draft: Partial<AlertRule> & Pick<AlertRule, "name">, enable: boolean) => string;
  updateRule: (id: string, patch: Partial<AlertRule>) => void;
}

const SEVERITY_UI: Record<string, RuleSeverity> = {
  critical: "Critical",
  warning: "Warning",
  info: "Info",
};

const SEVERITY_API: Record<RuleSeverity, string> = {
  Critical: "critical",
  Warning: "warning",
  Info: "info",
};

const METRIC_FROM_LABEL: Record<string, string> = {
  "cpu usage": "cpu.usage_pct",
  "cpu.usage_pct": "cpu.usage_pct",
  "cpu.max": "cpu.max",
  "cpu max": "cpu.max",
  memory: "mem.used_pct",
  "mem.used_pct": "mem.used_pct",
  "memory usage": "mem.used_pct",
  disk: "disk.used_pct",
  "disk.used_pct": "disk.used_pct",
  "disk usage": "disk.used_pct",
  "net in": "net.rx_bps",
  "net.rx_bps": "net.rx_bps",
  "net out": "net.tx_bps",
  "net.tx_bps": "net.tx_bps",
};

const METRIC_LABEL: Record<string, { metric: string; unit: string }> = {
  "cpu.usage_pct": { metric: "CPU usage", unit: "%" },
  "cpu.max": { metric: "CPU max", unit: "%" },
  "mem.used_pct": { metric: "Memory usage", unit: "%" },
  "disk.used_pct": { metric: "Disk usage", unit: "%" },
  "net.rx_bps": { metric: "Net in", unit: "bps" },
  "net.tx_bps": { metric: "Net out", unit: "bps" },
};

function targetTypeFor(resource: Resource | undefined): TargetType {
  if (!resource) return "VM";
  switch (resource.kind) {
    case "network":
      return "Network";
    case "storage":
      return "VM";
    default:
      return "VM";
  }
}

function durationLabel(seconds: number | null): string | undefined {
  if (seconds == null || seconds <= 0) return undefined;
  if (seconds % 60 === 0) return `${seconds / 60}m`;
  return `${seconds}s`;
}

function parseDurationSeconds(duration?: string): number | null {
  if (!duration) return null;
  const m = /^(\d+)(m|s|h)?$/i.exec(duration.trim());
  if (!m) return null;
  const n = Number(m[1]);
  const u = (m[2] || "s").toLowerCase();
  if (u === "h") return n * 3600;
  if (u === "m") return n * 60;
  return n;
}

function mapApiRule(api: ApiAlertRule, resourcesById: Map<string, Resource>): AlertRule {
  const resource = resourcesById.get(api.resourceId);
  const label = METRIC_LABEL[api.metricName] ?? { metric: api.metricName, unit: "" };
  const condition: RuleCondition = {
    metric: label.metric,
    operator: (api.operator as RuleCondition["operator"]) || ">",
    value: api.threshold,
    unit: label.unit,
    duration: durationLabel(api.durationSeconds),
    evaluationInterval: "15s",
  };
  const severity = SEVERITY_UI[api.severity] ?? "Warning";
  return {
    id: api.id,
    name: api.name,
    description: api.description,
    type: "Threshold",
    severity,
    status: api.enabled ? "Enabled" : "Disabled",
    target: resource?.name || resource?.hostname || api.resourceId,
    targetType: targetTypeFor(resource),
    condition,
    notifications: {
      channels: ["Email"],
      recipients: [],
      escalationMinutes: 0,
      repeatInterval: "",
      respectQuietHours: false,
    },
    lastFiredAt: null,
    fired24h: 0,
    fireHistory: new Array(24).fill(0),
    metric: [],
    recentFires: [],
    audit: [],
    updatedBy: "api",
    updatedAt: api.updatedAt,
    mutedUntil: null,
    tags: [],
  };
}

function resolveMetricName(condition?: RuleCondition): string | null {
  if (!condition) return null;
  const key = condition.metric.trim().toLowerCase();
  return METRIC_FROM_LABEL[key] ?? (key.includes(".") ? key : null);
}

function resolveResourceId(target: string | undefined, resources: Resource[]): string | null {
  if (!target) return null;
  const t = target.trim().toLowerCase();
  const hit = resources.find(
    (r) => r.id === target || r.name.toLowerCase() === t || r.hostname.toLowerCase() === t,
  );
  return hit?.id ?? null;
}

/**
 * Alert Rules from `GET /api/alert-rules`. Keeps `UseAlertRulesResult` so the
 * dashboard stays unchanged. Mock-only fields (anomaly, Slack, fire history)
 * stay empty. Mute maps to disable (no mute column in the API yet).
 *
 * `?rulesError=1` forces the first load to fail (Retry works).
 */
export function useAlertRules(filters: RuleFilters): UseAlertRulesResult {
  const [allRules, setAllRules] = useState<AlertRule[]>([]);
  const [resources, setResources] = useState<Resource[]>([]);
  const [status, setStatus] = useState<RulesStatus>("loading");
  const attemptRef = useRef(0);
  const resourcesRef = useRef<Resource[]>([]);
  resourcesRef.current = resources;

  const load = useCallback(() => {
    let cancelled = false;
    setStatus("loading");
    const attempt = attemptRef.current;
    attemptRef.current += 1;

    const forcedError = typeof window !== "undefined" && window.location.search.includes("rulesError=1");
    if (forcedError && attempt === 0) {
      setAllRules([]);
      setStatus("error");
      return () => {
        cancelled = true;
      };
    }

    void Promise.all([listAlertRules(), listResources()])
      .then(([rules, res]) => {
        if (cancelled) return;
        const byId = new Map(res.map((r) => [r.id, r]));
        setResources(res);
        setAllRules(rules.map((rule) => mapApiRule(rule, byId)));
        setStatus("success");
      })
      .catch(() => {
        if (cancelled) return;
        setAllRules([]);
        setStatus("error");
      });

    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => load(), [load]);

  const toggleRule = useCallback((id: string) => {
    const rule = allRules.find((r) => r.id === id);
    if (!rule) return;
    void patchAlertRule(id, { enabled: rule.status !== "Enabled" }).then(() => load());
  }, [allRules, load]);

  const setRulesEnabled = useCallback((ids: string[], enabled: boolean) => {
    void Promise.all(ids.map((id) => patchAlertRule(id, { enabled }))).then(() => load());
  }, [load]);

  const muteRules = useCallback((ids: string[], _hours: number) => {
    // No mute in API v1 — disable instead.
    void Promise.all(ids.map((id) => patchAlertRule(id, { enabled: false }))).then(() => load());
  }, [load]);

  const unmuteRule = useCallback((id: string) => {
    void patchAlertRule(id, { enabled: true }).then(() => load());
  }, [load]);

  const deleteRules = useCallback((ids: string[]) => {
    void Promise.all(ids.map((id) => deleteAlertRule(id))).then(() => load());
  }, [load]);

  const duplicateRule = useCallback((id: string): string | null => {
    const source = allRules.find((r) => r.id === id);
    if (!source) return null;
    const resourceId = resolveResourceId(source.target, resourcesRef.current);
    const metricName = resolveMetricName(source.condition);
    if (!resourceId || !metricName) return null;
    void createAlertRule({
      name: `${source.name} (copy)`,
      description: source.description,
      resourceId,
      metricName,
      operator: source.condition.operator === ">" ? ">" : ">",
      threshold: source.condition.value,
      durationSeconds: parseDurationSeconds(source.condition.duration),
      severity: SEVERITY_API[source.severity],
      enabled: false,
    }).then(() => load());
    return "pending";
  }, [allRules, load]);

  const createRule = useCallback((draft: Partial<AlertRule> & Pick<AlertRule, "name">, enable: boolean): string => {
    const resourceId = resolveResourceId(draft.target, resourcesRef.current);
    const metricName = resolveMetricName(draft.condition);
    if (!resourceId || !metricName) {
      return "";
    }
    const pending = `pending-${Date.now()}`;
    void createAlertRule({
      name: draft.name.trim(),
      description: draft.description ?? "",
      resourceId,
      metricName,
      operator: ">",
      threshold: draft.condition?.value ?? 0,
      durationSeconds: parseDurationSeconds(draft.condition?.duration),
      severity: SEVERITY_API[draft.severity ?? "Warning"],
      enabled: enable,
    }).then(() => load());
    return pending;
  }, [load]);

  const updateRule = useCallback((id: string, patch: Partial<AlertRule>) => {
    const body: Parameters<typeof patchAlertRule>[1] = {};
    if (patch.name != null) body.name = patch.name;
    if (patch.description != null) body.description = patch.description;
    if (patch.severity != null) body.severity = SEVERITY_API[patch.severity];
    if (patch.status === "Enabled") body.enabled = true;
    if (patch.status === "Disabled" || patch.status === "Muted") body.enabled = false;
    if (patch.target != null) {
      const rid = resolveResourceId(patch.target, resourcesRef.current);
      if (rid) body.resourceId = rid;
    }
    if (patch.condition != null) {
      const metricName = resolveMetricName(patch.condition);
      if (metricName) body.metricName = metricName;
      body.operator = patch.condition.operator;
      body.threshold = patch.condition.value;
      body.durationSeconds = parseDurationSeconds(patch.condition.duration);
    }
    void patchAlertRule(id, body).then(() => load());
  }, [load]);

  const rules = useMemo(() => {
    const tokens = filters.query.toLowerCase().split(/\s+/).filter(Boolean);
    const severityRank: Record<string, number> = { Critical: 0, Warning: 1, Info: 2 };
    return allRules
      .filter((rule) => {
        if (filters.type !== "all" && rule.type !== filters.type) return false;
        if (filters.statusSelection.length > 0 && !filters.statusSelection.includes(rule.status)) return false;
        if (filters.severity.length > 0 && !filters.severity.includes(rule.severity)) return false;
        if (filters.targetTypes.length > 0 && !filters.targetTypes.includes(rule.targetType)) return false;
        if (filters.firedOnly && rule.fired24h <= 0) return false;
        if (tokens.length > 0) {
          const conditionText = formatCondition(rule.condition);
          const haystack = `${rule.id} ${rule.name} ${rule.description} ${rule.target} ${rule.targetType} ${conditionText}`.toLowerCase();
          if (!tokens.every((token) => haystack.includes(token))) return false;
        }
        return true;
      })
      .sort((a, b) => severityRank[a.severity] - severityRank[b.severity] || a.name.localeCompare(b.name));
  }, [allRules, filters]);

  const resourceTargets = useMemo(
    () =>
      [...resources]
        .map((r) => r.name || r.hostname)
        .filter(Boolean)
        .sort((a, b) => a.localeCompare(b)),
    [resources],
  );

  return {
    rules,
    allRules,
    resourceTargets,
    status,
    reload: load,
    toggleRule,
    setRulesEnabled,
    muteRules,
    unmuteRule,
    deleteRules,
    duplicateRule,
    createRule,
    updateRule,
  };
}
