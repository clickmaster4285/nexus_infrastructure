"use client";

import { useState, type FormEvent } from "react";
import { Check, Copy } from "lucide-react";

import { FormField as Field, formInputClass } from "@/components/shared/form-field";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useCreateEnrollmentToken, useEnrollmentTokens, useRevokeEnrollmentToken } from "@/hooks/useAgents";
import { useResources } from "@/hooks/useResources";
import { api, getApiErrorMessage } from "@/lib/api";
import { copyText } from "@/lib/utils";
import type { CreatedEnrollmentToken, EnrollmentToken, EnrollmentTokenState } from "@/lib/agents-api";

const NEW_SERVER = "__new__";
const EXPIRY_OPTIONS = [
  { value: "1", label: "1 hour" },
  { value: "24", label: "24 hours" },
  { value: "168", label: "7 days" },
];

const STATE_VARIANT: Record<EnrollmentTokenState, "success" | "secondary" | "warning" | "destructive"> = {
  active: "success",
  used: "secondary",
  expired: "warning",
  revoked: "destructive",
};

function apiUrl(): string {
  return (process.env.NEXT_PUBLIC_API_URL || api.defaults.baseURL || "").replace(/\/+$/, "");
}

function formatDate(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

interface InstallAgentDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  siteId: string;
  /** Preset and lock the "attach to existing server" choice. */
  attachResourceId?: string;
}

export function InstallAgentDialog({ open, onOpenChange, siteId, attachResourceId }: InstallAgentDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] w-[min(36rem,calc(100vw-2rem))] overflow-y-auto">
        {/* Keyed body: state (including the one-time secret) is dropped when the dialog closes. */}
        {open && <InstallAgentBody key={`${siteId}:${attachResourceId ?? ""}`} siteId={siteId} attachResourceId={attachResourceId} onClose={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function CopyButton({ value, label }: { value: string; label: string }) {
  const [status, setStatus] = useState<"idle" | "copied" | "failed">("idle");
  async function copy() {
    const ok = await copyText(value);
    setStatus(ok ? "copied" : "failed");
    window.setTimeout(() => setStatus("idle"), ok ? 1500 : 6000);
  }
  return (
    <span className="flex shrink-0 flex-col items-end gap-1">
      <Button type="button" variant="outline" onClick={copy} aria-label={label}>
        {status === "copied" ? <Check size={14} /> : <Copy size={14} />}
        {status === "copied" ? "Copied" : "Copy"}
      </Button>
      <span aria-live="polite" className="max-w-48 text-right text-[0.625rem] text-destructive">
        {status === "failed" ? "Copy failed — select the text and press Ctrl+C" : ""}
      </span>
    </span>
  );
}

function CommandBlock({ command }: { command: string }) {
  return (
    <div className="flex items-start gap-2 rounded-md border border-border bg-muted/40 p-2">
      <code
        tabIndex={0}
        onClick={(e) => selectAll(e.currentTarget)}
        onFocus={(e) => selectAll(e.currentTarget)}
        className="min-w-0 flex-1 cursor-text break-all font-mono text-[0.6875rem] text-foreground"
      >
        {command}
      </code>
      <CopyButton value={command} label={`Copy command: ${command}`} />
    </div>
  );
}

function selectAll(el: HTMLElement) {
  const selection = window.getSelection();
  if (!selection) return;
  const range = document.createRange();
  range.selectNodeContents(el);
  selection.removeAllRanges();
  selection.addRange(range);
}

function InstallAgentBody({ siteId, attachResourceId, onClose }: { siteId: string; attachResourceId?: string; onClose: () => void }) {
  const [label, setLabel] = useState("");
  const [expires, setExpires] = useState("24");
  const [attach, setAttach] = useState(attachResourceId ?? NEW_SERVER);
  const [formError, setFormError] = useState("");
  const [created, setCreated] = useState<CreatedEnrollmentToken | null>(null);
  const createToken = useCreateEnrollmentToken(siteId);

  const serversQuery = useResources({ siteId, kind: "server" });
  const attachable = (serversQuery.data ?? []).filter((r) => r.source === "manual");
  const serverNames = new Map((serversQuery.data ?? []).map((r) => [r.id, r.name]));

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFormError("");
    try {
      const token = await createToken.mutateAsync({
        label: label.trim() || undefined,
        expiresInHours: Number(expires),
        resourceId: attach === NEW_SERVER ? undefined : attach,
      });
      setCreated(token);
    } catch (err) {
      setFormError(getApiErrorMessage(err, "Could not create the token"));
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>Install Agent</DialogTitle>
        <DialogDescription>
          Create a one-time enrollment token, then run the commands on the server to start reporting metrics.
        </DialogDescription>
      </DialogHeader>

      {created ? (
        <EnrollPanel token={created} onDone={() => setCreated(null)} />
      ) : (
        <form onSubmit={handleSubmit} noValidate className="grid grid-cols-2 gap-3">
          <Field label="Label" className="col-span-2">
            <Input autoFocus value={label} onChange={(e) => setLabel(e.target.value)} maxLength={80} placeholder="e.g. rack 4 web servers" className={formInputClass} />
          </Field>
          <Field label="Expires">
            <Select value={expires} onValueChange={setExpires}>
              <SelectTrigger className={formInputClass} aria-label="Expires"><SelectValue /></SelectTrigger>
              <SelectContent>
                {EXPIRY_OPTIONS.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
              </SelectContent>
            </Select>
          </Field>
          <Field label="Attach to existing server">
            <Select value={attach} onValueChange={setAttach} disabled={Boolean(attachResourceId)}>
              <SelectTrigger className={formInputClass} aria-label="Attach to existing server"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={NEW_SERVER}>No — create a new server</SelectItem>
                {attachable.map((r) => <SelectItem key={r.id} value={r.id}>{r.name}</SelectItem>)}
              </SelectContent>
            </Select>
          </Field>

          {formError && <p role="alert" className="col-span-2 rounded-md bg-destructive/10 px-3 py-2 text-[0.6875rem] text-destructive">{formError}</p>}

          <DialogFooter className="col-span-2 mt-1">
            <Button type="button" variant="outline" onClick={onClose} disabled={createToken.isPending}>Close</Button>
            <Button type="submit" disabled={createToken.isPending}>{createToken.isPending ? "Creating…" : "Create Token"}</Button>
          </DialogFooter>
        </form>
      )}

      <TokenList siteId={siteId} serverNames={serverNames} />
    </>
  );
}

function EnrollPanel({ token, onDone }: { token: CreatedEnrollmentToken; onDone: () => void }) {
  const url = apiUrl();
  const insecure = url.startsWith("http://") ? " --insecure-http" : "";
  const commands = [
    "scp nexus-agent <user>@<host>:~",
    `sudo ./nexus-agent enroll --url ${url} --token ${token.token}${insecure}`,
    "sudo ./nexus-agent install-service",
  ];
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1.5">
        <span className="text-[0.625rem] font-medium text-muted-foreground">Enrollment token</span>
        <div className="flex items-center gap-2">
          <Input readOnly value={token.token} onFocus={(e) => e.currentTarget.select()} aria-label="Enrollment token" className={`${formInputClass} font-mono`} />
          <CopyButton value={token.token} label="Copy token" />
        </div>
        <p className="text-[0.625rem] font-medium text-warning">Shown once. Copy it now.</p>
      </div>
      <div className="flex flex-col gap-2">
        {commands.map((c) => <CommandBlock key={c} command={c} />)}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>Create another</Button>
      </DialogFooter>
    </div>
  );
}

function TokenList({ siteId, serverNames }: { siteId: string; serverNames: Map<string, string> }) {
  const tokensQuery = useEnrollmentTokens(siteId);
  const revoke = useRevokeEnrollmentToken(siteId);
  const [confirmingId, setConfirmingId] = useState<string | null>(null);
  const [error, setError] = useState("");

  async function handleRevoke(token: EnrollmentToken) {
    setError("");
    try {
      await revoke.mutateAsync(token.id);
    } catch (err) {
      setError(getApiErrorMessage(err, "Could not revoke the token"));
    } finally {
      setConfirmingId(null);
    }
  }

  const tokens = tokensQuery.data ?? [];
  return (
    <section className="mt-2 flex flex-col gap-2 border-t border-border pt-3" aria-label="Enrollment tokens">
      <h3 className="text-[0.6875rem] font-semibold text-foreground">Enrollment tokens</h3>
      {error && <p role="alert" className="rounded-md bg-destructive/10 px-3 py-2 text-[0.6875rem] text-destructive">{error}</p>}
      {tokensQuery.isPending ? (
        <p className="text-[0.6875rem] text-muted-foreground">Loading tokens…</p>
      ) : tokensQuery.isError ? (
        <p className="text-[0.6875rem] text-destructive">{getApiErrorMessage(tokensQuery.error, "Could not load tokens")}</p>
      ) : tokens.length === 0 ? (
        <p className="text-[0.6875rem] text-muted-foreground">No tokens yet.</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border">
          {tokens.map((t) => (
            <li key={t.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-[0.6875rem]">
              <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="truncate font-medium text-foreground">{t.label || "Untitled token"}</span>
                <span className="text-[0.625rem] text-muted-foreground">
                  Expires {formatDate(t.expiresAt)} · {t.uses} {t.uses === 1 ? "use" : "uses"}
                  {t.resourceId ? ` · attaches to ${serverNames.get(t.resourceId) ?? "a server"}` : " · creates a new server"}
                </span>
              </div>
              <Badge variant={STATE_VARIANT[t.state]}>{t.state}</Badge>
              {t.state === "active" &&
                (confirmingId === t.id ? (
                  <span className="flex items-center gap-2">
                    <span className="text-destructive">Revoke?</span>
                    <Button type="button" variant="outline" onClick={() => setConfirmingId(null)} disabled={revoke.isPending}>Keep</Button>
                    <Button type="button" variant="destructive" onClick={() => handleRevoke(t)} disabled={revoke.isPending}>{revoke.isPending ? "Revoking…" : "Revoke"}</Button>
                  </span>
                ) : (
                  <Button type="button" variant="ghost" onClick={() => setConfirmingId(t.id)} className="text-destructive hover:bg-destructive/10 hover:text-destructive">Revoke</Button>
                ))}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
