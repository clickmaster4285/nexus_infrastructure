"use client";

import { useQuery } from "@tanstack/react-query";
import { getResource, listResources, type ResourceFilters } from "@/lib/resources-api";

export const resourceKeys = {
  all: ["resources"] as const,
  list: (filters: ResourceFilters = {}) => [...resourceKeys.all, "list", filters] as const,
  detail: (id: string) => [...resourceKeys.all, "detail", id] as const,
};

/** Both filters optional: `useResources()` returns every live resource. */
export function useResources(filters: ResourceFilters = {}) {
  return useQuery({
    queryKey: resourceKeys.list(filters),
    queryFn: () => listResources(filters),
  });
}

export function useResource(id: string | null | undefined) {
  return useQuery({
    queryKey: resourceKeys.detail(id ?? ""),
    queryFn: () => getResource(id as string),
    enabled: Boolean(id),
  });
}
