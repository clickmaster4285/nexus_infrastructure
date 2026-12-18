/**
 * Network device types / helpers for topology and related mock pages.
 *
 * The Network Devices list page reads `/api/resources?kind=network`. The old
 * 86-device seed fleet was removed after that swap; topology stays empty
 * until it is wired to the same inventory.
 */

export type NetworkDeviceStatus = "Online" | "Warning" | "Offline";
export type NetworkDeviceType = "Switch" | "Router" | "Firewall" | "Access Point";

export interface NetworkDevice {
  id: string;
  name: string;
  ip: string;
  type: NetworkDeviceType;
  maker: string;
  location: string;
  status: NetworkDeviceStatus;
  uptime: number;
  latencyMs: number;
  seen: string;
}

/** Empty — list page uses the resources API. */
export const networkDevices: NetworkDevice[] = [];

export const NETWORK_TOTAL = 0;
export const NETWORK_ONLINE = 0;
export const NETWORK_WARNING = 0;
export const NETWORK_OFFLINE = 0;
export const NETWORK_AVG_UPTIME = 0;
export const NETWORK_AVG_LATENCY = 0;
export const NETWORK_HEALTH_PCT = 0;

export const networkWarningDevices: NetworkDevice[] = [];
export const networkOfflineDevices: NetworkDevice[] = [];

export interface NetworkDeviceSiteRow {
  name: string;
  devices: number;
  health: number;
  status: "healthy" | "warning" | "critical";
}

export const networkDeviceSites: NetworkDeviceSiteRow[] = [];
export const networkWorstSites: NetworkDeviceSiteRow[] = [];

export const networkDeviceTypes = [
  { key: "Switch" as const, name: "Switches", color: "oklch(0.6311 0.1762 253.47)", count: 0, percent: "0%", width: 0 },
  { key: "Router" as const, name: "Routers", color: "oklch(0.7729 0.1535 163.22)", count: 0, percent: "0%", width: 0 },
  { key: "Firewall" as const, name: "Firewalls", color: "oklch(0.709 0.1592 293.54)", count: 0, percent: "0%", width: 0 },
  { key: "Access Point" as const, name: "Access Points", color: "oklch(0.8369 0.1644 84.43)", count: 0, percent: "0%", width: 0 },
];

export const networkManufacturers = (["Cisco", "HP", "Juniper", "Huawei", "Others"] as const).map((name) => ({
  name,
  count: 0,
  percent: 0,
  width: "0%",
}));

export interface NetworkAlert {
  id: string;
  title: string;
  device: string;
  site: string;
  time: string;
  tone: "critical" | "warning" | "info";
}

export const networkAlerts: NetworkAlert[] = [];
export const NETWORK_OPEN_ALERTS = 0;

export const networkHealthTrend: Record<"24H" | "7D" | "30D", Array<{ time: string; healthy: number; warning: number; offline: number }>> = {
  "24H": [],
  "7D": [],
  "30D": [],
};
