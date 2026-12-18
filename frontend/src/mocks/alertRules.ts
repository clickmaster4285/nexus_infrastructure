/**
 * Alert Rules domain types shared by the Alert Rules UI and related mocks.
 *
 * Live rules come from `/api/alert-rules` via `useAlertRules`. The old 25-rule
 * seed list was removed after that swap. HOST_TYPE / TARGET_* remain as
 * editor placeholders until the create form loads real resources.
 */

export type RuleType = "Threshold" | "Anomaly" | "Composite";
export type RuleStatus = "Enabled" | "Muted" | "Disabled";
export type RuleSeverity = "Critical" | "Warning" | "Info";
export type NotificationChannel = "Email" | "Slack" | "PagerDuty" | "Webhook";
export type TargetType = "API" | "Web" | "Database" | "VM" | "Cache" | "Network";

export interface RuleCondition {
  metric: string;
  operator: ">" | "<" | "=";
  value: number;
  unit: string;
  /** e.g. "5m"; omit for point-in-time conditions like certificate expiry. */
  duration?: string;
  /** How often the condition is evaluated, e.g. "30s". */
  evaluationInterval?: string;
  /** Composite: how `conditions` are joined. */
  op?: "AND" | "OR";
  /** Composite: child conditions. When present, `metric` mirrors the first child. */
  conditions?: RuleCondition[];
}

export interface NotificationPolicy {
  channels: NotificationChannel[];
  recipients: string[];
  escalationMinutes: number;
  repeatInterval: string;
  respectQuietHours: boolean;
}

export interface RackPoint {
  epochMs: number;
  /** Short axis label, e.g. "14:05". */
  time: string;
  value: number;
}

export interface RuleAuditEntry {
  id: string;
  at: string;
  epochMs: number;
  actor: string;
  action: string;
}

export interface RuleFire {
  id: string;
  at: string;
  epochMs: number;
  detail: string;
}

export interface AlertRule {
  id: string;
  name: string;
  description: string;
  type: RuleType;
  severity: RuleSeverity;
  status: RuleStatus;
  target: string;
  targetType: TargetType;
  condition: RuleCondition;
  notifications: NotificationPolicy;
  /** Disabled/muted rules have a stale or null value and fired24h === 0. */
  lastFiredAt: string | null;
  /** Fires in the last 24h; equals the sum of fireHistory. */
  fired24h: number;
  /** 24 hourly buckets (index 23 = current hour). All-zero for disabled/muted rules. */
  fireHistory: number[];
  /** Metric snapshot for the drawer chart (last 24h, 30min step). */
  metric: RackPoint[];
  /** Up to 3 most recent fires; empty for rules that never fired. */
  recentFires: RuleFire[];
  audit: RuleAuditEntry[];
  updatedBy: string;
  updatedAt: string;
  /** Muted rules record when the mute expires. */
  mutedUntil: string | null;
  tags: string[];
  /** Optional environment scope (editor, Target step); display-only. */
  environment?: string;
  /** Hosts/groups excluded from the rule; display-only. */
  exclude?: string[];
}

/** Editor target labels until create uses `/api/resources`. */
export const HOST_TYPE: Record<string, TargetType> = {
  "api-server-01": "API",
  "api-server-02": "API",
  "web-app-01": "Web",
  "web-02": "Web",
  "db-01": "Database",
  "app-server-02": "VM",
  "worker-01": "VM",
  "cache-01": "Cache",
  "edge-01": "Network",
  "pay-01": "API",
  "storage-01": "VM",
};

export const TARGET_HOSTS = Object.keys(HOST_TYPE);
export const TARGET_GROUPS = ["prod-api", "prod-web", "prod-db", "prod-cache", "prod-edge"] as const;

export const GROUP_TYPE: Record<string, TargetType> = {
  "prod-api": "API",
  "prod-web": "Web",
  "prod-db": "Database",
  "prod-cache": "Cache",
  "prod-edge": "Network",
};

/**
 * Empty — Alert Rules page uses the API. Mutable so capacity-planning can
 * still push temporary forecast rules in-memory.
 */
export const ALERT_RULE_LIST: AlertRule[] = [];

/** Kept for the older import style; prefer ALERT_RULE_LIST for new code. */
export const ALERT_RULES = ALERT_RULE_LIST;

export const RULE_SEVERITIES: RuleSeverity[] = ["Critical", "Warning", "Info"];
export const RULE_TYPES: RuleType[] = ["Threshold", "Anomaly", "Composite"];
export const TARGET_TYPES: TargetType[] = ["API", "Web", "Database", "VM", "Cache", "Network"];
export const RULE_STATUSES: RuleStatus[] = ["Enabled", "Muted", "Disabled"];
export const NOTIFICATION_CHANNELS: NotificationChannel[] = ["Email", "Slack", "PagerDuty", "Webhook"];
