"use client";

import { useState, type FormEvent, type ReactNode } from "react";
import axios from "axios";
import { Trash2 } from "lucide-react";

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
import { useCreateSite, useDeleteSite, useUpdateSite } from "@/hooks/useSites";
import { getApiErrorMessage } from "@/lib/api";
import { SITE_STATUSES, type CreateSiteInput, type Site, type SiteStatus } from "@/lib/sites-api";
import { SITE_STATUS_LABEL } from "@/utils/siteStats";

type FormValues = {
  name: string;
  code: string;
  city: string;
  country: string;
  countryCode: string;
  lat: string;
  lng: string;
  status: SiteStatus;
};

type FieldErrors = Partial<Record<keyof FormValues, string>>;

const EMPTY: FormValues = { name: "", code: "", city: "", country: "", countryCode: "", lat: "", lng: "", status: "healthy" };

function toValues(site: Site): FormValues {
  return {
    name: site.name,
    code: site.code,
    city: site.city,
    country: site.country,
    countryCode: site.countryCode,
    lat: `${site.lat}`,
    lng: `${site.lng}`,
    status: site.status,
  };
}

/** Same rules as the Go handler (`siteBody.validate`), so most mistakes never reach the API. */
function validate(values: FormValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.name.trim()) errors.name = "Name is required";
  if (!values.code.trim()) errors.code = "Code is required";
  const cc = values.countryCode.trim();
  if (cc && !/^[A-Za-z]{2}$/.test(cc)) errors.countryCode = "Use 2 letters, e.g. US";
  const lat = Number(values.lat);
  if (values.lat.trim() === "" || Number.isNaN(lat)) errors.lat = "Latitude is required";
  else if (lat < -90 || lat > 90) errors.lat = "Must be between -90 and 90";
  const lng = Number(values.lng);
  if (values.lng.trim() === "" || Number.isNaN(lng)) errors.lng = "Longitude is required";
  else if (lng < -180 || lng > 180) errors.lng = "Must be between -180 and 180";
  return errors;
}

function toInput(values: FormValues): CreateSiteInput {
  return {
    name: values.name.trim(),
    code: values.code.trim().toUpperCase(),
    city: values.city.trim(),
    country: values.country.trim(),
    countryCode: values.countryCode.trim().toUpperCase(),
    lat: Number(values.lat),
    lng: Number(values.lng),
    status: values.status,
  };
}

/** PATCH only what changed, so the request matches the user's intent. */
function changedFields(site: Site, input: CreateSiteInput): Partial<CreateSiteInput> {
  const diff: Partial<CreateSiteInput> = {};
  (Object.keys(input) as (keyof CreateSiteInput)[]).forEach((key) => {
    if (input[key] !== site[key]) (diff as Record<string, unknown>)[key] = input[key];
  });
  return diff;
}

const labelClass = "flex flex-col gap-1.5 text-[0.625rem] font-medium text-[oklch(0.5073_0.0467_254.24)] dark:text-[oklch(0.7879_0.0377_252.13)]";
const inputClass = "h-[2.125rem] text-[0.6875rem]";

function Field({ label, error, children, className }: { label: string; error?: string; children: ReactNode; className?: string }) {
  return (
    <label className={`${labelClass} ${className ?? ""}`}>
      {label}
      {children}
      {error && <span className="text-[0.625rem] font-normal text-destructive">{error}</span>}
    </label>
  );
}

interface SiteFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Edit this site; omit (or null) to create a new one. */
  site?: Site | null;
  onSaved?: (site: Site, mode: "created" | "updated" | "deleted") => void;
}

export function SiteFormDialog({ open, onOpenChange, site, onSaved }: SiteFormDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[min(32rem,calc(100vw-2rem))]">
        {/* Keyed body: state resets every time the dialog opens or the target site changes. */}
        {open && <SiteForm key={site?.id ?? "new"} site={site ?? null} onClose={() => onOpenChange(false)} onSaved={onSaved} />}
      </DialogContent>
    </Dialog>
  );
}

function SiteForm({ site, onClose, onSaved }: { site: Site | null; onClose: () => void; onSaved?: SiteFormDialogProps["onSaved"] }) {
  const editing = site !== null;
  const [values, setValues] = useState<FormValues>(site ? toValues(site) : EMPTY);
  const [errors, setErrors] = useState<FieldErrors>({});
  const [formError, setFormError] = useState("");
  const createSite = useCreateSite();
  const updateSite = useUpdateSite();
  const deleteSite = useDeleteSite();
  const saving = createSite.isPending || updateSite.isPending;
  const busy = saving || deleteSite.isPending;
  const [confirmingDelete, setConfirmingDelete] = useState(false);

  const set = <K extends keyof FormValues>(key: K) => (value: FormValues[K]) => {
    setValues((current) => ({ ...current, [key]: value }));
    setErrors((current) => ({ ...current, [key]: undefined }));
  };

  function handleError(err: unknown) {
    const message = getApiErrorMessage(err, "Could not save the site");
    if (axios.isAxiosError(err) && err.response?.status === 409) setErrors((current) => ({ ...current, code: message }));
    else setFormError(message);
  }

  async function handleDelete() {
    if (!site) return;
    setFormError("");
    try {
      await deleteSite.mutateAsync(site.id);
      onSaved?.(site, "deleted");
      onClose();
    } catch (err) {
      setConfirmingDelete(false);
      setFormError(getApiErrorMessage(err, "Could not delete the site"));
    }
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFormError("");
    const found = validate(values);
    setErrors(found);
    if (Object.keys(found).length > 0) return;

    const input = toInput(values);
    try {
      if (site) {
        const diff = changedFields(site, input);
        if (Object.keys(diff).length === 0) return onClose();
        const saved = await updateSite.mutateAsync({ id: site.id, input: diff });
        onSaved?.(saved, "updated");
      } else {
        const saved = await createSite.mutateAsync(input);
        onSaved?.(saved, "created");
      }
      onClose();
    } catch (err) {
      handleError(err);
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{editing ? `Edit ${site.code}` : "Add Server Site"}</DialogTitle>
        <DialogDescription>
          {editing ? "Update this site's details. Only changed fields are saved." : "A data center, office or edge location. Servers and devices are attached to a site."}
        </DialogDescription>
      </DialogHeader>
      <form onSubmit={handleSubmit} noValidate className="grid grid-cols-2 gap-3">
        <Field label="Name *" error={errors.name} className="col-span-2">
          <Input autoFocus value={values.name} onChange={(e) => set("name")(e.target.value)} placeholder="e.g. Frankfurt Data Center" className={inputClass} aria-invalid={Boolean(errors.name)} />
        </Field>
        <Field label="Code *" error={errors.code}>
          <Input value={values.code} onChange={(e) => set("code")(e.target.value)} placeholder="e.g. DC-6" className={`${inputClass} uppercase placeholder:normal-case`} aria-invalid={Boolean(errors.code)} />
        </Field>
        <Field label="Status">
          <Select value={values.status} onValueChange={(value) => set("status")(value as SiteStatus)}>
            <SelectTrigger className={inputClass} aria-label="Status"><SelectValue /></SelectTrigger>
            <SelectContent>
              {SITE_STATUSES.map((status) => <SelectItem key={status} value={status}>{SITE_STATUS_LABEL[status]}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
        <Field label="City">
          <Input value={values.city} onChange={(e) => set("city")(e.target.value)} placeholder="e.g. Frankfurt" className={inputClass} />
        </Field>
        <Field label="Country">
          <Input value={values.country} onChange={(e) => set("country")(e.target.value)} placeholder="e.g. Germany" className={inputClass} />
        </Field>
        <Field label="Country code" error={errors.countryCode}>
          <Input value={values.countryCode} onChange={(e) => set("countryCode")(e.target.value)} placeholder="e.g. DE" maxLength={2} className={`${inputClass} uppercase placeholder:normal-case`} aria-invalid={Boolean(errors.countryCode)} />
        </Field>
        <div aria-hidden="true" />
        <Field label="Latitude *" error={errors.lat}>
          <Input type="number" step="any" inputMode="decimal" value={values.lat} onChange={(e) => set("lat")(e.target.value)} placeholder="e.g. 50.1109" className={inputClass} aria-invalid={Boolean(errors.lat)} />
        </Field>
        <Field label="Longitude *" error={errors.lng}>
          <Input type="number" step="any" inputMode="decimal" value={values.lng} onChange={(e) => set("lng")(e.target.value)} placeholder="e.g. 8.6821" className={inputClass} aria-invalid={Boolean(errors.lng)} />
        </Field>

        {formError && <p role="alert" className="col-span-2 rounded-md bg-destructive/10 px-3 py-2 text-[0.6875rem] text-destructive">{formError}</p>}

        {confirmingDelete && site ? (
          <DialogFooter className="col-span-2 mt-1 rounded-md bg-destructive/10 px-3 py-2">
            <p className="mr-auto text-[0.6875rem] text-destructive">Delete {site.code}? It disappears from the list and map, and its code can be reused.</p>
            <Button type="button" variant="outline" onClick={() => setConfirmingDelete(false)} disabled={busy}>Keep</Button>
            <Button type="button" variant="destructive" onClick={handleDelete} disabled={busy}>{deleteSite.isPending ? "Deleting…" : "Delete Site"}</Button>
          </DialogFooter>
        ) : (
          <DialogFooter className="col-span-2 mt-1">
            {editing && <Button type="button" variant="ghost" onClick={() => setConfirmingDelete(true)} disabled={busy} className="mr-auto text-destructive hover:bg-destructive/10 hover:text-destructive"><Trash2 size={16} />Delete</Button>}
            <Button type="button" variant="outline" onClick={onClose} disabled={busy}>Cancel</Button>
            <Button type="submit" disabled={busy}>{saving ? "Saving…" : editing ? "Save Changes" : "Add Site"}</Button>
          </DialogFooter>
        )}
      </form>
    </>
  );
}
