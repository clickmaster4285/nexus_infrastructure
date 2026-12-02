"use client";

import { useState, type FormEvent } from "react";
import axios from "axios";
import { Trash2 } from "lucide-react";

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
import { useCreateResource, useDeleteResource, useUpdateResource } from "@/hooks/useResources";
import { useSites } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import {
  MANUAL_RESOURCE_STATUSES,
  RESOURCE_KINDS,
  type CreateResourceInput,
  type Resource,
  type ResourceKind,
  type ResourceStatus,
  type UpdateResourceInput,
} from "@/lib/resources-api";
import { RESOURCE_KIND_LABEL, RESOURCE_STATUS_LABEL, resourceAttr } from "@/utils/resourceStats";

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
  /** May be `pending` only when editing a discovered resource that isn't approved yet. */
  status: ResourceStatus;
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

/** Attribute keys this form manages, per kind. Other keys are left untouched on edit. */
const MANAGED_ATTRIBUTES: Record<ResourceKind, Array<keyof FormValues>> = {
  server: ["os", "provider", "role"],
  network: ["deviceType"],
  iot: ["deviceType"],
  storage: ["capacityTB"],
  other: [],
};
const ALL_MANAGED = ["os", "provider", "role", "deviceType", "capacityTB"] as const;

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
/** Loose client check; the Go handler (netip.ParseAddr) is the real validator. */
const looksLikeIp = (value: string) => IPV4.test(value) || (/^[0-9a-fA-F:.]+$/.test(value) && value.includes(":"));

const EMPTY: FormValues = {
  siteId: "", kind: "server", name: "", hostname: "", ip: "", publicIp: "",
  vendor: "", model: "", environment: "", status: "online", tags: "", externalId: "",
  os: "", provider: "", role: "", deviceType: "", capacityTB: "",
};

function toValues(resource: Resource): FormValues {
  return {
    siteId: resource.siteId,
    kind: resource.kind,
    name: resource.name,
    hostname: resource.hostname,
    ip: resource.ip ?? "",
    publicIp: resource.publicIp ?? "",
    vendor: resource.vendor,
    model: resource.model,
    environment: resource.environment,
    status: resource.status,
    tags: resource.tags.join(", "),
    externalId: resource.externalId ?? "",
    os: resourceAttr(resource, "os"),
    provider: resourceAttr(resource, "provider"),
    role: resourceAttr(resource, "role"),
    deviceType: resourceAttr(resource, "deviceType"),
    capacityTB: resourceAttr(resource, "capacityTB"),
  };
}

/** Same rules as the Go handler. */
function validate(values: FormValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.siteId) errors.siteId = "Pick a site";
  if (!values.name.trim()) errors.name = "Name is required";
  if (values.ip.trim() && !looksLikeIp(values.ip.trim())) errors.ip = "Not a valid IP address";
  if (values.publicIp.trim() && !looksLikeIp(values.publicIp.trim())) errors.publicIp = "Not a valid IP address";
  if (values.capacityTB.trim() && !(Number(values.capacityTB) > 0)) errors.capacityTB = "Must be a positive number";
  return errors;
}

/**
 * Builds `attributes` from the kind-specific fields. On edit, keys the form
 * doesn't manage (e.g. from an agent) are kept; managed keys of other kinds are dropped.
 */
function toAttributes(values: FormValues, base: Record<string, unknown> = {}): Record<string, unknown> {
  const attributes: Record<string, unknown> = { ...base };
  for (const key of ALL_MANAGED) delete attributes[key];
  for (const key of MANAGED_ATTRIBUTES[values.kind]) {
    const raw = values[key].trim();
    if (!raw) continue;
    if (key === "capacityTB") attributes[key] = Number(raw);
    else if (key === "deviceType") attributes[key] = raw.toLowerCase().replaceAll(" ", "-");
    else attributes[key] = raw;
  }
  return attributes;
}

const splitTags = (tags: string) => tags.split(",").map((tag) => tag.trim()).filter(Boolean);

function toCreateInput(values: FormValues): CreateResourceInput {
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
    status: values.status === "pending" ? "online" : values.status,
    tags: splitTags(values.tags),
    externalId: values.externalId.trim(),
    attributes: toAttributes(values),
  };
}

/** Key-order-independent JSON, so `{a,b}` and `{b,a}` compare equal. */
function stableJson(value: Record<string, unknown>): string {
  return JSON.stringify(Object.keys(value).sort().map((key) => [key, value[key]]));
}

/** PATCH only what changed, so the request matches the user's intent. */
function changedFields(resource: Resource, values: FormValues): UpdateResourceInput {
  const diff: UpdateResourceInput = {};
  const text = (key: "name" | "hostname" | "vendor" | "model" | "environment") => {
    const next = values[key].trim();
    if (next !== resource[key]) diff[key] = next;
  };
  if (values.siteId !== resource.siteId) diff.siteId = values.siteId;
  if (values.kind !== resource.kind) diff.kind = values.kind;
  text("name"); text("hostname"); text("vendor"); text("model"); text("environment");
  if (values.ip.trim() !== (resource.ip ?? "")) diff.ip = values.ip.trim();
  if (values.publicIp.trim() !== (resource.publicIp ?? "")) diff.publicIp = values.publicIp.trim();
  if (values.externalId.trim() !== (resource.externalId ?? "")) diff.externalId = values.externalId.trim();
  if (values.status !== resource.status && values.status !== "pending") diff.status = values.status;
  const tags = splitTags(values.tags);
  if (tags.join("\u0000") !== resource.tags.join("\u0000")) diff.tags = tags;
  const attributes = toAttributes(values, resource.attributes);
  if (stableJson(attributes) !== stableJson(resource.attributes)) diff.attributes = attributes;
  return diff;
}

export type ResourceSavedMode = "created" | "updated" | "deleted";

interface ResourceFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Edit this resource; omit (or null) to add a new one. */
  resource?: Resource | null;
  /** When adding: pre-select (and lock) the site, e.g. from a Site Detail page. */
  siteId?: string;
  /** When adding: pre-select (and lock) the kind, e.g. "server" from All Servers. */
  kind?: ResourceKind;
  onSaved?: (resource: Resource, mode: ResourceSavedMode) => void;
}

export function ResourceFormDialog({ open, onOpenChange, resource, siteId, kind, onSaved }: ResourceFormDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[calc(100vh-2rem)] w-[min(36rem,calc(100vw-2rem))] overflow-y-auto">
        {/* Keyed body: state resets every time the dialog opens or the target changes. */}
        {open && (
          <ResourceForm
            key={resource?.id ?? `new-${siteId ?? ""}-${kind ?? ""}`}
            resource={resource ?? null}
            lockedSiteId={resource ? undefined : siteId}
            lockedKind={resource ? undefined : kind}
            onClose={() => onOpenChange(false)}
            onSaved={onSaved}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function ResourceForm({ resource, lockedSiteId, lockedKind, onClose, onSaved }: {
  resource: Resource | null;
  lockedSiteId?: string;
  lockedKind?: ResourceKind;
  onClose: () => void;
  onSaved?: ResourceFormDialogProps["onSaved"];
}) {
  const editing = resource !== null;
  const { data: sites = [], isPending: sitesLoading } = useSites();
  const createResource = useCreateResource();
  const updateResource = useUpdateResource();
  const deleteResource = useDeleteResource();
  const [values, setValues] = useState<FormValues>(resource ? toValues(resource) : { ...EMPTY, siteId: lockedSiteId ?? "", kind: lockedKind ?? "server" });
  const [errors, setErrors] = useState<FieldErrors>({});
  const [formError, setFormError] = useState("");
  const [confirmingDelete, setConfirmingDelete] = useState(false);

  const saving = createResource.isPending || updateResource.isPending;
  const busy = saving || deleteResource.isPending;

  const set = <K extends keyof FormValues>(key: K) => (value: FormValues[K]) => {
    setValues((current) => ({ ...current, [key]: value }));
    setErrors((current) => ({ ...current, [key]: undefined }));
  };
  const text = (key: keyof FormValues) => ({ value: values[key], onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(key)(e.target.value as never), className: formInputClass });

  const lockedSite = lockedSiteId ? sites.find((site) => site.id === lockedSiteId) : undefined;
  const kindLabel = RESOURCE_KIND_LABEL[values.kind].toLowerCase();

  function handleError(err: unknown, fallback: string) {
    const message = getApiErrorMessage(err, fallback);
    const status = axios.isAxiosError(err) ? err.response?.status : undefined;
    if (status === 409) setErrors((current) => ({ ...current, externalId: message }));
    else if (message === "site not found") setErrors((current) => ({ ...current, siteId: "This site no longer exists" }));
    else setFormError(message);
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFormError("");
    const found = validate(values);
    setErrors(found);
    if (Object.keys(found).length > 0) return;
    try {
      if (resource) {
        const diff = changedFields(resource, values);
        if (Object.keys(diff).length === 0) return onClose();
        const saved = await updateResource.mutateAsync({ id: resource.id, input: diff });
        onSaved?.(saved, "updated");
      } else {
        const saved = await createResource.mutateAsync(toCreateInput(values));
        onSaved?.(saved, "created");
      }
      onClose();
    } catch (err) {
      handleError(err, resource ? "Could not save the resource" : "Could not add the resource");
    }
  }

  async function handleDelete() {
    if (!resource) return;
    setFormError("");
    try {
      await deleteResource.mutateAsync(resource.id);
      onSaved?.(resource, "deleted");
      onClose();
    } catch (err) {
      setConfirmingDelete(false);
      setFormError(getApiErrorMessage(err, "Could not delete the resource"));
    }
  }

  const title = editing
    ? `Edit ${resource.name}`
    : `${lockedKind ? `Add ${RESOURCE_KIND_LABEL[lockedKind]}` : "Add Resource"}${lockedSite ? ` to ${lockedSite.code}` : ""}`;
  const description = editing
    ? "Update this resource's details. Only changed fields are saved."
    : `Add a ${lockedKind ? kindLabel : "server, network device or IoT device"} by hand. Agents and network discovery will add them automatically later.`;

  return (
    <>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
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
            <SelectContent>
              {/* Keep a non-standard value that came from the API selectable. */}
              {[...new Set([...ENVIRONMENTS, ...(values.environment ? [values.environment] : [])])].map((env) => <SelectItem key={env} value={env}>{env}</SelectItem>)}
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="Status">
          <Select value={values.status} onValueChange={(value) => set("status")(value as ResourceStatus)}>
            <SelectTrigger className={formInputClass} aria-label="Status"><SelectValue /></SelectTrigger>
            <SelectContent>
              {/* "Pending approval" only shows for a discovered resource; picking any other status approves it. */}
              {resource?.status === "pending" && <SelectItem value="pending" disabled>{RESOURCE_STATUS_LABEL.pending}</SelectItem>}
              {MANUAL_RESOURCE_STATUSES.map((s) => <SelectItem key={s} value={s}>{RESOURCE_STATUS_LABEL[s]}</SelectItem>)}
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="Tags (comma-separated)">
          <Input {...text("tags")} placeholder="e.g. web, frontend" />
        </FormField>
        <FormField label="External ID" error={errors.externalId}>
          <Input {...text("externalId")} placeholder="e.g. serial:ABC123 (optional)" aria-invalid={Boolean(errors.externalId)} />
        </FormField>

        {formError && <p role="alert" className="col-span-2 rounded-md bg-destructive/10 px-3 py-2 text-[0.6875rem] text-destructive">{formError}</p>}

        {confirmingDelete && resource ? (
          <DialogFooter className="col-span-2 mt-1 rounded-md bg-destructive/10 px-3 py-2">
            <p className="mr-auto text-[0.6875rem] text-destructive">Delete {resource.name}? It disappears from every list and its site&apos;s count.</p>
            <Button type="button" variant="outline" onClick={() => setConfirmingDelete(false)} disabled={busy}>Keep</Button>
            <Button type="button" variant="destructive" onClick={handleDelete} disabled={busy}>{deleteResource.isPending ? "Deleting…" : "Delete"}</Button>
          </DialogFooter>
        ) : (
          <DialogFooter className="col-span-2 mt-1">
            {editing && <Button type="button" variant="ghost" onClick={() => setConfirmingDelete(true)} disabled={busy} className="mr-auto text-destructive hover:bg-destructive/10 hover:text-destructive"><Trash2 size={16} />Delete</Button>}
            <Button type="button" variant="outline" onClick={onClose} disabled={busy}>Cancel</Button>
            <Button type="submit" disabled={busy}>{saving ? "Saving…" : editing ? "Save Changes" : lockedKind ? `Add ${RESOURCE_KIND_LABEL[lockedKind]}` : "Add Resource"}</Button>
          </DialogFooter>
        )}
      </form>
    </>
  );
}
