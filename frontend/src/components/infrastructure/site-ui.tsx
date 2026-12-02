import type { ReactNode } from "react";

import type { Site, SiteStatus } from "@/lib/sites-api";
import { SITE_STATUS_COLOR, SITE_STATUS_LABEL } from "@/utils/siteStats";

/** Small pieces shared by the Server Sites list and the Site Detail page. */

export function SiteStatusBadge({ status }: { status: SiteStatus }) {
  const style: Record<SiteStatus, string> = {
    healthy: "bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300",
    degraded: "bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300",
    offline: "bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300",
    maintenance: "bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300",
  };
  return <span className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2 py-1 text-[0.6875rem] font-semibold ${style[status]}`}><i className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: SITE_STATUS_COLOR[status] }} />{SITE_STATUS_LABEL[status]}</span>;
}

export function PanelMessage({ children }: { children: ReactNode }) {
  return <div className="grid min-h-[9rem] flex-1 place-items-center px-4 text-center text-[0.75rem] text-muted-foreground">{children}</div>;
}

export function siteLocation(site: Site): string {
  return [site.city, site.country].filter(Boolean).join(", ") || "—";
}
