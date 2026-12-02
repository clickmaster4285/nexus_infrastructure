"use client";

import { useState } from "react";
import { Download, KeyRound } from "lucide-react";

import { Panel } from "@/components/shared/panel";
import { Button } from "@/components/ui/button";
import { useResourceAgent, useRevokeResourceAgent } from "@/hooks/useAgents";
import { useNow } from "@/hooks/useNow";
import { getApiErrorMessage } from "@/lib/api";
import type { Resource } from "@/lib/resources-api";
import { lastSeenLabel } from "@/utils/resourceStats";
import { isAgentOffline } from "@/utils/metricStats";

export function AgentOfflineBadge({ resource, now }: { resource: Resource; now: number }) {
  if (!isAgentOffline(resource, now)) return null;
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap rounded-full bg-rose-100 px-2 py-1 text-[0.6875rem] font-semibold text-rose-700 dark:bg-rose-950 dark:text-rose-300">
      <i className="h-1.5 w-1.5 rounded-full bg-rose-500" />Agent offline
    </span>
  );
}

const dateFormat = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric" });

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[8rem_minmax(0,1fr)] items-center gap-3 border-b border-border/70 py-2 text-[0.75rem] last:border-0">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-foreground">{children}</dd>
    </div>
  );
}

export function AgentPanel({ resource, onInstall }: { resource: Resource; onInstall: () => void }) {
  const isAgent = resource.source === "agent";
  const agentQuery = useResourceAgent(resource.id, { enabled: isAgent });
  const revoke = useRevokeResourceAgent(resource.id);
  const now = useNow(15_000);
  const [confirming, setConfirming] = useState(false);
  const agent = agentQuery.data;
  const canInstall = resource.kind === "server" && (resource.source === "manual" || agentQuery.data === null);

  return (
    <Panel title="Agent" className="min-w-0 p-4" showOptions={false}>
      {isAgent && agentQuery.isPending ? (
        <p className="py-3 text-[0.75rem] text-muted-foreground">Loading…</p>
      ) : isAgent && agentQuery.isError ? (
        <p className="py-3 text-[0.75rem] text-rose-600">{getApiErrorMessage(agentQuery.error)}</p>
      ) : agent ? (
        <>
          <dl className="mt-1">
            <Row label="Version">{agent.version || "—"}</Row>
            <Row label="Machine ID"><span className="font-mono text-[0.6875rem]" title={agent.machineId}>{agent.machineId.slice(0, 12)}{agent.machineId.length > 12 ? "…" : ""}</span></Row>
            <Row label="Enrolled">{dateFormat.format(new Date(agent.enrolledAt))}</Row>
            <Row label="Last report">{lastSeenLabel(agent.lastSeenAt, now)}</Row>
          </dl>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {confirming ? (
              <>
                <span className="text-[0.75rem] text-muted-foreground">Revoke this agent&apos;s key? It will stop reporting.</span>
                <Button
                  variant="destructive"
                  disabled={revoke.isPending}
                  onClick={() => revoke.mutate(undefined, { onSuccess: () => setConfirming(false) })}
                >{revoke.isPending ? "Revoking…" : "Confirm revoke"}</Button>
                <Button variant="outline" disabled={revoke.isPending} onClick={() => setConfirming(false)}>Cancel</Button>
              </>
            ) : (
              <Button variant="outline" onClick={() => setConfirming(true)}><KeyRound size={16} />Revoke key</Button>
            )}
          </div>
          {revoke.isError && <p className="mt-2 text-[0.75rem] text-rose-600">{getApiErrorMessage(revoke.error, "Could not revoke the key")}</p>}
        </>
      ) : (
        <div className="flex flex-wrap items-center gap-3 py-2 text-[0.75rem] text-muted-foreground">
          <span>No agent installed.</span>
          {canInstall && <Button variant="outline" onClick={onInstall}><Download size={16} />Install Agent</Button>}
        </div>
      )}
    </Panel>
  );
}
