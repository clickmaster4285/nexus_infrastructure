"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createSite,
  deleteSite,
  getSite,
  listSites,
  updateSite,
  type CreateSiteInput,
  type Site,
  type UpdateSiteInput,
} from "@/lib/sites-api";

export const siteKeys = {
  all: ["sites"] as const,
  list: () => [...siteKeys.all, "list"] as const,
  detail: (id: string) => [...siteKeys.all, "detail", id] as const,
};

export function useSites() {
  return useQuery({
    queryKey: siteKeys.list(),
    queryFn: listSites,
  });
}

export function useSite(id: string | null | undefined) {
  return useQuery({
    queryKey: siteKeys.detail(id ?? ""),
    queryFn: () => getSite(id as string),
    enabled: Boolean(id),
  });
}

export function useCreateSite() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateSiteInput) => createSite(input),
    onSuccess: (site) => {
      queryClient.setQueryData(siteKeys.detail(site.id), site);
      void queryClient.invalidateQueries({ queryKey: siteKeys.list() });
    },
  });
}

export function useUpdateSite() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: UpdateSiteInput }) => updateSite(id, input),
    onSuccess: (site: Site) => {
      queryClient.setQueryData(siteKeys.detail(site.id), site);
      void queryClient.invalidateQueries({ queryKey: siteKeys.list() });
    },
  });
}

export function useDeleteSite() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => deleteSite(id),
    onSuccess: (_data, id) => {
      queryClient.removeQueries({ queryKey: siteKeys.detail(id) });
      void queryClient.invalidateQueries({ queryKey: siteKeys.list() });
    },
  });
}
