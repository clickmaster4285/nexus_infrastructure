"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createResource,
  deleteResource,
  getResource,
  listResources,
  updateResource,
  type CreateResourceInput,
  type ResourceFilters,
  type UpdateResourceInput,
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
    // Agent reports move lastSeenAt; poll only when an agent-sourced row is present.
    refetchInterval: (query) => ((query.state.data ?? []).some((r) => r.source === "agent") ? 15_000 : false),
  });
}

export function useResource(id: string | null | undefined) {
  return useQuery({
    queryKey: resourceKeys.detail(id ?? ""),
    queryFn: () => getResource(id as string),
    enabled: Boolean(id),
    refetchInterval: (query) => (query.state.data?.source === "agent" ? 15_000 : false),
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

export function useUpdateResource() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateResourceInput }) => updateResource(id, input),
    onSuccess: (resource) => {
      queryClient.setQueryData(resourceKeys.detail(resource.id), resource);
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
    },
  });
}

export function useDeleteResource() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => deleteResource(id),
    onSuccess: (_data, id) => {
      queryClient.removeQueries({ queryKey: resourceKeys.detail(id) });
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
    },
  });
}
