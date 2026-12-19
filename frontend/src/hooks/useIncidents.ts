/**
 * Incidents from `GET /api/incidents`. Return shape matches the old mock hook
 * so dashboards stay unchanged. Postmortem / action items are local stubs (v1).
 *
 * Error state: `?incidentsError=1` forces the first load to fail (Retry works).
 */
"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import {
  createIncident,
  listIncidents,
  patchIncident,
  type ApiIncident,
  type ApiIncidentTimelineEntry,
} from "@/lib/incidents-api";
import {
  type DeclareIncidentInput,
  type Incident,
  type IncidentRestoreSnapshot,
  type IncidentSeverity,
  type IncidentStatus,
  type IncidentTimelineEntry,
  type TimelineEntryType,
} from "@/mocks/incidents";

export type IncidentsStatus = "loading" | "error" | "success";

export interface UseIncidentsResult {
  incidents: Incident[];
  status: IncidentsStatus;
  /** Re-runs the fetch (used by the error state's Retry button). */
  reload: () => void;
  acknowledge: (ids: string[]) => void;
  resolve: (ids: string[]) => void;
  assign: (ids: string[], person: string | null) => void;
  changeSeverity: (ids: string[], severity: IncidentSeverity) => void;
  changeStatus: (ids: string[], status: IncidentStatus) => void;
  escalate: (ids: string[]) => void;
  addUpdate: (id: string, text: string, type: "update" | "note" | "status") => void;
  /** Creates via API; returns the new id (await this before navigating). */
  declareIncident: (input: DeclareIncidentInput) => Promise<string>;
  toggleActionItem: (incidentId: string, itemId: string) => void;
  restore: (snapshot: IncidentRestoreSnapshot[]) => void;
  startPostmortem: (id: string) => void;
}

const EMPTY_POSTMORTEM = {
  status: "None" as const,
  summary: "",
  rootCause: "",
  impact: "",
  actionItems: [] as Incident["postmortem"]["actionItems"],
};

const TIMELINE_TYPES = new Set<TimelineEntryType>(["created", "acknowledged", "update", "escalated", "resolved"]);

function mapTimelineEntry(e: ApiIncidentTimelineEntry): IncidentTimelineEntry {
  const epochMs = Date.parse(e.at) || Date.now();
  const type = (TIMELINE_TYPES.has(e.type as TimelineEntryType) ? e.type : "update") as TimelineEntryType;
  return { id: e.id, at: e.at, epochMs, type, author: e.author, text: e.text };
}

function mapApiIncident(a: ApiIncident): Incident {
  return {
    id: a.id,
    title: a.title,
    severity: a.severity,
    status: a.status,
    commander: a.commander,
    assignee: a.assignee || null,
    team: a.team,
    affectedServices: a.affectedServices ?? [],
    affectedHosts: a.affectedHosts ?? [],
    linkedAlertIds: a.linkedAlertIds ?? [],
    impact: a.impact,
    startedAt: a.startedAt,
    acknowledgedAt: a.acknowledgedAt,
    resolvedAt: a.resolvedAt,
    rootCause: a.rootCause || "Under investigation.",
    timeline: (a.timeline ?? []).map(mapTimelineEntry),
    postmortem: { ...EMPTY_POSTMORTEM },
    tags: a.tags ?? [],
  };
}

/**
 * Incidents page data from the API. Same actions as the mock hook where the
 * server supports them; postmortem helpers are no-ops until a later piece.
 */
export function useIncidents(): UseIncidentsResult {
  const [incidents, setIncidents] = useState<Incident[]>([]);
  const [status, setStatus] = useState<IncidentsStatus>("loading");
  const attemptRef = useRef(0);

  const load = useCallback(() => {
    let cancelled = false;
    setStatus("loading");
    const attempt = attemptRef.current;
    attemptRef.current += 1;

    const forcedError = typeof window !== "undefined" && window.location.search.includes("incidentsError=1");
    if (forcedError && attempt === 0) {
      setIncidents([]);
      setStatus("error");
      return () => {
        cancelled = true;
      };
    }

    void listIncidents()
      .then((rows) => {
        if (cancelled) return;
        setIncidents(rows.map(mapApiIncident));
        setStatus("success");
      })
      .catch(() => {
        if (cancelled) return;
        setIncidents([]);
        setStatus("error");
      });

    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => load(), [load]);

  const runPatch = useCallback(
    async (ids: string[], body: Parameters<typeof patchIncident>[1]) => {
      await Promise.all(ids.map((id) => patchIncident(id, body)));
      load();
    },
    [load],
  );

  const acknowledge = useCallback(
    (ids: string[]) => {
      // No dedicated ack endpoint — move open incidents to Identified (sets acknowledged_at on server).
      void runPatch(
        ids.filter((id) => {
          const inc = incidents.find((i) => i.id === id);
          return inc && inc.status !== "Resolved";
        }),
        { status: "Identified" },
      );
    },
    [incidents, runPatch],
  );

  const resolve = useCallback(
    (ids: string[]) => {
      void runPatch(ids, { status: "Resolved" });
    },
    [runPatch],
  );

  const assign = useCallback(
    (ids: string[], person: string | null) => {
      void runPatch(ids, { assignee: person });
    },
    [runPatch],
  );

  const changeSeverity = useCallback(
    (ids: string[], severity: IncidentSeverity) => {
      void runPatch(ids, { severity });
    },
    [runPatch],
  );

  const changeStatus = useCallback(
    (ids: string[], next: IncidentStatus) => {
      void runPatch(ids, { status: next });
    },
    [runPatch],
  );

  const escalate = useCallback((_ids: string[]) => {
    // No escalate API in v1 — timeline-only escalate comes later.
  }, []);

  const addUpdate = useCallback((id: string, text: string, type: "update" | "note" | "status") => {
    // No notes API yet — local timeline only until refresh.
    const label = type === "note" ? "Internal note" : type === "status" ? "Status update" : "Update posted";
    const now = Date.now();
    const entry: IncidentTimelineEntry = {
      id: `local-${now}`,
      at: new Date(now).toISOString(),
      epochMs: now,
      type: "update",
      author: "you",
      text: `${label}: ${text}`,
    };
    setIncidents((current) =>
      current.map((incident) => (incident.id === id ? { ...incident, timeline: [...incident.timeline, entry] } : incident)),
    );
  }, []);

  const declareIncident = useCallback(
    async (input: DeclareIncidentInput): Promise<string> => {
      const created = await createIncident({
        title: input.title.trim(),
        severity: input.severity,
        commander: input.commander,
        assignee: input.assignee,
        team: input.team,
        impact: input.impactSummary.trim() || "Impact under assessment.",
        affectedServices: [...input.services],
        affectedHosts: [...input.hosts],
        linkedAlertIds: [...input.linkedAlertIds],
        tags: [...input.tags],
      });
      load();
      return created.id;
    },
    [load],
  );

  const toggleActionItem = useCallback((_incidentId: string, _itemId: string) => {
    // Postmortem not persisted in v1.
  }, []);

  const restore = useCallback(
    (snapshot: IncidentRestoreSnapshot[]) => {
      void (async () => {
        await Promise.all(
          snapshot.map((item) =>
            patchIncident(item.id, {
              status: item.status,
              severity: item.severity,
              assignee: item.assignee,
            }),
          ),
        );
        load();
      })();
    },
    [load],
  );

  const startPostmortem = useCallback((_id: string) => {
    // Postmortem not persisted in v1.
  }, []);

  return {
    incidents,
    status,
    reload: load,
    acknowledge,
    resolve,
    assign,
    changeSeverity,
    changeStatus,
    escalate,
    addUpdate,
    declareIncident,
    toggleActionItem,
    restore,
    startPostmortem,
  };
}
