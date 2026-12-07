"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import axios from "axios";
import {
  createEnrollmentToken,
  getResourceAgent,
  listEnrollmentTokens,
  revokeEnrollmentToken,
  revokeResourceAgent,
  type CreateEnrollmentTokenInput,
} from "@/lib/agents-api";
import { metricKeys } from "@/hooks/useMetrics";
import { resourceKeys } from "@/hooks/useResources";

export const agentKeys = {
  all: ["agents"] as const,
  tokens: (siteId: string) => [...agentKeys.all, "tokens", siteId] as const,
  agent: (resourceId: string) => [...agentKeys.all, "agent", resourceId] as const,
};

export function useEnrollmentTokens(siteId: string | null | undefined) {
  return useQuery({
    queryKey: agentKeys.tokens(siteId ?? ""),
    queryFn: () => listEnrollmentTokens(siteId as string),
    enabled: Boolean(siteId),
  });
}

export function useCreateEnrollmentToken(siteId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateEnrollmentTokenInput) => createEnrollmentToken(siteId, input),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: agentKeys.tokens(siteId) });
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
    },
  });
}

export function useRevokeEnrollmentToken(siteId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => revokeEnrollmentToken(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: agentKeys.tokens(siteId) });
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
    },
  });
}

/** Resolves to `null` when the resource has no live agent (HTTP 404). */
export function useResourceAgent(resourceId: string | null | undefined, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: agentKeys.agent(resourceId ?? ""),
    queryFn: async () => {
      try {
        return await getResourceAgent(resourceId as string);
      } catch (err) {
        if (axios.isAxiosError(err) && err.response?.status === 404) return null;
        throw err;
      }
    },
    enabled: Boolean(resourceId) && (options.enabled ?? true),
    // Enroll / re-enroll happens on the host, not in this browser, so poll like the resource itself does.
    refetchInterval: 15_000,
  });
}

export function useRevokeResourceAgent(resourceId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => revokeResourceAgent(resourceId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: agentKeys.agent(resourceId) });
      void queryClient.invalidateQueries({ queryKey: resourceKeys.detail(resourceId) });
      void queryClient.invalidateQueries({ queryKey: [...resourceKeys.all, "list"] });
      void queryClient.invalidateQueries({ queryKey: metricKeys.ranges(resourceId) });
      void queryClient.invalidateQueries({ queryKey: metricKeys.latest(resourceId) });
    },
  });
}
