"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createResource,
  getResource,
  listResources,
  type CreateResourceInput,
  type ResourceFilters,
} from "@/lib/resources-api";

export const resourceKeys = {
  all: ["resources"] as const,
  list: (filters: ResourceFilters = {}) => [...resourceKeys.all, "list", filters] as const,
  detail: (id: string) => [...resourceKeys.all, "detail", id] as const,
};

/** Both filters optional: `useResources()` returns every live resource. */
export function useResources(filters: ResourceFilters = {}, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: resourceKeys.list(filters),
    queryFn: () => listResources(filters),
    enabled: options.enabled ?? true,
  });
}

export function useResource(id: string | null | undefined) {
  return useQuery({
    queryKey: resourceKeys.detail(id ?? ""),
    queryFn: () => getResource(id as string),
    enabled: Boolean(id),
  });
}

export function useCreateResource() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateResourceInput) => createResource(input),
    onSuccess: (resource) => {
      queryClient.setQueryData(resourceKeys.detail(resource.id), resource);
      // Every filtered list (site, kind, all) may include the new row.
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
    },
  });
}
