import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/** Dialog form styles shared by the site and resource forms. */
export const formLabelClass = "flex flex-col gap-1.5 text-[0.625rem] font-medium text-[oklch(0.5073_0.0467_254.24)] dark:text-[oklch(0.7879_0.0377_252.13)]";
export const formInputClass = "h-[2.125rem] text-[0.6875rem]";

/** Label + control + inline error, stacked. */
export function FormField({ label, error, children, className }: { label: string; error?: string; children: ReactNode; className?: string }) {
  return (
    <label className={cn(formLabelClass, className)}>
      {label}
      {children}
      {error && <span className="text-[0.625rem] font-normal text-destructive">{error}</span>}
    </label>
  );
}
