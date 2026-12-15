"use client";

import { useQuery } from "@tanstack/react-query";
import { defaultTimings, timingsKeys, type AppTimings } from "@/config/timings";
import { useMe } from "@/hooks/useAuth";
import { getConfigTimings } from "@/lib/config-api";

export { timingsKeys };

/** Server timings in React Query; defaults until logged in / loaded. */
export function useTimings(): AppTimings {
  const me = useMe();
  const q = useQuery({
    queryKey: timingsKeys.all,
    queryFn: getConfigTimings,
    enabled: me.isSuccess && Boolean(me.data),
    staleTime: 5 * 60_000,
    retry: 1,
  });
  return q.data ?? defaultTimings;
}
