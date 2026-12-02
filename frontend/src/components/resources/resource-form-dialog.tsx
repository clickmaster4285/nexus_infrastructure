"use client";

import { useState, type FormEvent } from "react";
import axios from "axios";

import { FormField, formInputClass } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useCreateResource } from "@/hooks/useResources";
import { useSites } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import {
  MANUAL_RESOURCE_STATUSES,
  RESOURCE_KINDS,
  type CreateResourceInput,
  type Resource,
  type ResourceKind,
} from "@/lib/resources-api";
import { RESOURCE_KIND_LABEL, RESOURCE_STATUS_LABEL } from "@/utils/resourceStats";

type ManualStatus = (typeof MANUAL_RESOURCE_STATUSES)[number];

type FormValues = {
  siteId: string;
  kind: ResourceKind;
  name: string;
  hostname: string;
  ip: string;
  publicIp: string;
  vendor: string;
  model: string;
  environment: string;
  status: ManualStatus;
  tags: string;
  externalId: string;
  // kind-specific → attributes
  os: string;
  provider: string;
  role: string;
  deviceType: string;
  capacityTB: string;
};

type FieldErrors = Partial<Record<keyof FormValues, string>>;

const NETWORK_DEVICE_TYPES = ["switch", "router", "firewall", "access-point", "load-balancer", "other"];
const ENVIRONMENTS = ["Production", "Staging", "Development", "Testing", "Office"];

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
/** Loose client check; the Go handler (netip.ParseAddr) is the real validator. */
const looksLikeIp = (value: string) => IPV4.test(value) || (/^[0-9a-fA-F:.]+$/.test(value) && value.includes(":"));

/** Same rules as the Go handler (`createResourceBody.toParams`). */
function validate(values: FormValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.siteId) errors.siteId = "Pick a site";
  if (!values.name.trim()) errors.name = "Name is required";
  if (values.ip.trim() && !looksLikeIp(values.ip.trim())) errors.ip = "Not a valid IP address";
  if (values.publicIp.trim() && !looksLikeIp(values.publicIp.trim())) errors.publicIp = "Not a valid IP address";
  if (values.capacityTB.trim() && !(Number(values.capacityTB) > 0)) errors.capacityTB = "Must be a positive number";
  return errors;
}

/** Kind-specific fields go into `attributes`, using the same keys as the seed data. */
function toAttributes(values: FormValues): Record<string, unknown> {
  const pick = (entries: Array<[string, string]>) =>
    Object.fromEntries(entries.map(([key, value]) => [key, value.trim()]).filter(([, value]) => value !== ""));
  switch (values.kind) {
    case "server":
      return pick([["os", values.os], ["provider", values.provider], ["role", values.role]]);
    case "network":
    case "iot":
      return pick([["deviceType", values.deviceType.trim().toLowerCase().replaceAll(" ", "-")]]);
    case "storage":
      return values.capacityTB.trim() ? { capacityTB: Number(values.capacityTB) } : {};
    default:
      return {};
  }
}

function toInput(values: FormValues): CreateResourceInput {
  return {
    siteId: values.siteId,
    kind: values.kind,
    name: values.name.trim(),
    hostname: values.hostname.trim(),
    ip: values.ip.trim(),
    publicIp: values.publicIp.trim(),
    vendor: values.vendor.trim(),
    model: values.model.trim(),
    environment: values.environment.trim(),
    status: values.status,
    tags: values.tags.split(",").map((tag) => tag.trim()).filter(Boolean),
    externalId: values.externalId.trim(),
    attributes: toAttributes(values),
  };
}

interface ResourceFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Pre-select (and lock) the site, e.g. when opened from a Site Detail page. */
  siteId?: string;
  /** Pre-select (and lock) the kind, e.g. "server" from All Servers. */
  kind?: ResourceKind;
  onCreated?: (resource: Resource) => void;
}

export function ResourceFormDialog({ open, onOpenChange, siteId, kind, onCreated }: ResourceFormDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[calc(100vh-2rem)] w-[min(36rem,calc(100vw-2rem))] overflow-y-auto">
        {/* Keyed body: state resets every time the dialog opens. */}
        {open && <ResourceForm key={`${siteId ?? ""}-${kind ?? ""}`} lockedSiteId={siteId} lockedKind={kind} onClose={() => onOpenChange(false)} onCreated={onCreated} />}
      </DialogContent>
    </Dialog>
  );
}

function ResourceForm({ lockedSiteId, lockedKind, onClose, onCreated }: { lockedSiteId?: string; lockedKind?: ResourceKind; onClose: () => void; onCreated?: (resource: Resource) => void }) {
  const { data: sites = [], isPending: sitesLoading } = useSites();
  const createResource = useCreateResource();
  const [values, setValues] = useState<FormValues>({
    siteId: lockedSiteId ?? "", kind: lockedKind ?? "server", name: "", hostname: "", ip: "", publicIp: "",
    vendor: "", model: "", environment: "", status: "online", tags: "", externalId: "",
    os: "", provider: "", role: "", deviceType: "", capacityTB: "",
  });
  const [errors, setErrors] = useState<FieldErrors>({});
  const [formError, setFormError] = useState("");

  const set = <K extends keyof FormValues>(key: K) => (value: FormValues[K]) => {
    setValues((current) => ({ ...current, [key]: value }));
    setErrors((current) => ({ ...current, [key]: undefined }));
  };
  const text = (key: keyof FormValues) => ({ value: values[key], onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(key)(e.target.value as never), className: formInputClass });

  const lockedSite = lockedSiteId ? sites.find((site) => site.id === lockedSiteId) : undefined;
  const kindLabel = RESOURCE_KIND_LABEL[values.kind].toLowerCase();

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFormError("");
    const found = validate(values);
    setErrors(found);
    if (Object.keys(found).length > 0) return;
    try {
      const created = await createResource.mutateAsync(toInput(values));
      onCreated?.(created);
      onClose();
    } catch (err) {
      const message = getApiErrorMessage(err, "Could not add the resource");
      const status = axios.isAxiosError(err) ? err.response?.status : undefined;
      if (status === 409) setErrors((current) => ({ ...current, externalId: message }));
      else if (message === "site not found") setErrors((current) => ({ ...current, siteId: "This site no longer exists" }));
      else setFormError(message);
    }
  }

  const saving = createResource.isPending;

  return (
    <>
      <DialogHeader>
        <DialogTitle>{lockedKind ? `Add ${RESOURCE_KIND_LABEL[lockedKind]}` : "Add Resource"}{lockedSite ? ` to ${lockedSite.code}` : ""}</DialogTitle>
        <DialogDescription>Add a {lockedKind ? kindLabel : "server, network device or IoT device"} by hand. Agents and network discovery will add them automatically later.</DialogDescription>
      </DialogHeader>
      <form onSubmit={handleSubmit} noValidate className="grid grid-cols-2 gap-3">
        <FormField label="Site *" error={errors.siteId}>
          <Select value={values.siteId} onValueChange={set("siteId")} disabled={Boolean(lockedSiteId) || sitesLoading}>
            <SelectTrigger className={formInputClass} aria-label="Site" aria-invalid={Boolean(errors.siteId)}><SelectValue placeholder={sitesLoading ? "Loading sites…" : "Choose a site"} /></SelectTrigger>
            <SelectContent>{sites.map((site) => <SelectItem key={site.id} value={site.id}>{site.code} · {site.name}</SelectItem>)}</SelectContent>
          </Select>
        </FormField>
        <FormField label="Kind *">
          <Select value={values.kind} onValueChange={(value) => set("kind")(value as ResourceKind)} disabled={Boolean(lockedKind)}>
            <SelectTrigger className={formInputClass} aria-label="Kind"><SelectValue /></SelectTrigger>
            <SelectContent>{RESOURCE_KINDS.map((k) => <SelectItem key={k} value={k}>{RESOURCE_KIND_LABEL[k]}</SelectItem>)}</SelectContent>
          </Select>
        </FormField>

        <FormField label="Name *" error={errors.name}>
          <Input autoFocus {...text("name")} placeholder={values.kind === "server" ? "e.g. web-02" : "e.g. lon-core-sw-02"} aria-invalid={Boolean(errors.name)} />
        </FormField>
        <FormField label="Hostname">
          <Input {...text("hostname")} placeholder="e.g. web-02.example.com" />
        </FormField>
        <FormField label="IP address" error={errors.ip}>
          <Input {...text("ip")} placeholder="e.g. 10.10.1.20" inputMode="decimal" aria-invalid={Boolean(errors.ip)} />
        </FormField>
        <FormField label="Public IP" error={errors.publicIp}>
          <Input {...text("publicIp")} placeholder="optional" inputMode="decimal" aria-invalid={Boolean(errors.publicIp)} />
        </FormField>
        <FormField label="Vendor">
          <Input {...text("vendor")} placeholder="e.g. Dell, Cisco" />
        </FormField>
        <FormField label="Model">
          <Input {...text("model")} placeholder="e.g. PowerEdge R650" />
        </FormField>

        {values.kind === "server" && <>
          <FormField label="Operating system">
            <Input {...text("os")} placeholder="e.g. Ubuntu 24.04 LTS" />
          </FormField>
          <FormField label="Provider">
            <Input {...text("provider")} placeholder="e.g. On-prem, AWS" />
          </FormField>
          <FormField label="Role">
            <Input {...text("role")} placeholder="e.g. web, db, cache" />
          </FormField>
          <div aria-hidden="true" />
        </>}
        {values.kind === "network" && <>
          <FormField label="Device type">
            <Select value={values.deviceType} onValueChange={set("deviceType")}>
              <SelectTrigger className={formInputClass} aria-label="Device type"><SelectValue placeholder="Choose a type" /></SelectTrigger>
              <SelectContent>{NETWORK_DEVICE_TYPES.map((t) => <SelectItem key={t} value={t}>{t.replace("-", " ").replace(/^\w/, (c) => c.toUpperCase())}</SelectItem>)}</SelectContent>
            </Select>
          </FormField>
          <div aria-hidden="true" />
        </>}
        {values.kind === "iot" && <>
          <FormField label="Device type">
            <Input {...text("deviceType")} placeholder="e.g. ups, pdu, temperature-sensor" />
          </FormField>
          <div aria-hidden="true" />
        </>}
        {values.kind === "storage" && <>
          <FormField label="Capacity (TB)" error={errors.capacityTB}>
            <Input {...text("capacityTB")} type="number" step="any" min="0" placeholder="e.g. 96" aria-invalid={Boolean(errors.capacityTB)} />
          </FormField>
          <div aria-hidden="true" />
        </>}

        <FormField label="Environment">
          <Select value={values.environment} onValueChange={set("environment")}>
            <SelectTrigger className={formInputClass} aria-label="Environment"><SelectValue placeholder="Choose (optional)" /></SelectTrigger>
            <SelectContent>{ENVIRONMENTS.map((env) => <SelectItem key={env} value={env}>{env}</SelectItem>)}</SelectContent>
          </Select>
        </FormField>
        <FormField label="Status">
          <Select value={values.status} onValueChange={(value) => set("status")(value as ManualStatus)}>
            <SelectTrigger className={formInputClass} aria-label="Status"><SelectValue /></SelectTrigger>
            <SelectContent>{MANUAL_RESOURCE_STATUSES.map((s) => <SelectItem key={s} value={s}>{RESOURCE_STATUS_LABEL[s]}</SelectItem>)}</SelectContent>
          </Select>
        </FormField>
        <FormField label="Tags (comma-separated)">
          <Input {...text("tags")} placeholder="e.g. web, frontend" />
        </FormField>
        <FormField label="External ID" error={errors.externalId}>
          <Input {...text("externalId")} placeholder="e.g. serial:ABC123 (optional)" aria-invalid={Boolean(errors.externalId)} />
        </FormField>

        {formError && <p role="alert" className="col-span-2 rounded-md bg-destructive/10 px-3 py-2 text-[0.6875rem] text-destructive">{formError}</p>}

        <DialogFooter className="col-span-2 mt-1">
          <Button type="button" variant="outline" onClick={onClose} disabled={saving}>Cancel</Button>
          <Button type="submit" disabled={saving}>{saving ? "Adding…" : lockedKind ? `Add ${RESOURCE_KIND_LABEL[lockedKind]}` : "Add Resource"}</Button>
        </DialogFooter>
      </form>
    </>
  );
}
