"use client";

import { useId, useState } from "react";
import { Loader2, SquarePen } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Field, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import { formatDate } from "@/src/lib/format";
import { updateClientKey } from "@/src/lib/actions";
import { AllowedModelsCombobox } from "./allowed-models-combobox";
import type { AllowedModelOption } from "./allowed-models-combobox";

export type EditableKey = {
  id: number;
  name: string;
  allowedModels: Array<string>;
  monthlyBudgetUsd: number | null;
  rpmLimit: number | null;
  tpmLimit: number | null;
  expiresAt: number | null;
};

export function EditKeyDialog({
  clientKey,
  modelOptions,
}: {
  clientKey: EditableKey;
  modelOptions: Array<AllowedModelOption>;
}) {
  const [open, setOpen] = useState(false);
  const [session, setSession] = useState(0);

  function handleOpenChange(next: boolean) {
    if (next) {
      setSession((current) => current + 1);
    }

    setOpen(next);
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button variant="ghost" size="xs" type="button">
            <SquarePen className="size-3.5" />
            Edit
          </Button>
        }
      />
      <EditKeyDialogContent key={session} clientKey={clientKey} modelOptions={modelOptions} onClose={() => setOpen(false)} />
    </Dialog>
  );
}

function EditKeyDialogContent({
  clientKey,
  modelOptions,
  onClose,
}: {
  clientKey: EditableKey;
  modelOptions: Array<AllowedModelOption>;
  onClose: () => void;
}) {
  const id = useId();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const expiryItems: Array<{ value: string; label: string }> = [
    { value: "keep", label: `Keep current (${clientKey.expiresAt ? formatDate(clientKey.expiresAt) : "never"})` },
    { value: "never", label: "Never" },
    { value: "30d", label: "30 days" },
    { value: "90d", label: "90 days" },
    { value: "1y", label: "1 year" },
  ];

  async function submit(formData: FormData) {
    setPending(true);
    setError(undefined);
    const result = await updateClientKey({}, formData);
    setPending(false);

    if (result.ok) {
      toast.add({ title: "Key updated", description: clientKey.name, type: "success" });
      onClose();
    } else if (result.error) {
      setError(result.error);
    }
  }

  return (
    <DialogContent className="sm:max-w-xl">
      <DialogHeader>
        <DialogTitle>Edit key</DialogTitle>
        <DialogDescription>
          {clientKey.name} · <span className="font-mono">{clientKey.id}</span>
        </DialogDescription>
      </DialogHeader>

      <form action={submit}>
        <input type="hidden" name="id" value={clientKey.id} />
        <FieldGroup>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field className="sm:col-span-2">
              <FieldLabel htmlFor={`${id}-name`}>Name</FieldLabel>
              <Input id={`${id}-name`} name="name" defaultValue={clientKey.name} required />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-expiry`}>Expires</FieldLabel>
              <Select items={expiryItems} name="expiresIn" defaultValue="keep">
                <SelectTrigger id={`${id}-expiry`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {expiryItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          </div>

          <AllowedModelsCombobox options={modelOptions} initialValues={clientKey.allowedModels} />

          <div className="grid gap-4 sm:grid-cols-3">
            <Field>
              <FieldLabel htmlFor={`${id}-budget`}>Monthly budget</FieldLabel>
              <Input
                id={`${id}-budget`}
                name="monthlyBudgetUsd"
                defaultValue={clientKey.monthlyBudgetUsd ?? ""}
                placeholder="USD"
                inputMode="decimal"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-rpm`}>Requests / minute</FieldLabel>
              <Input
                id={`${id}-rpm`}
                name="rpmLimit"
                defaultValue={clientKey.rpmLimit ?? ""}
                placeholder="Unlimited"
                inputMode="numeric"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-tpm`}>Tokens / minute</FieldLabel>
              <Input
                id={`${id}-tpm`}
                name="tpmLimit"
                defaultValue={clientKey.tpmLimit ?? ""}
                placeholder="Unlimited"
                inputMode="numeric"
              />
            </Field>
          </div>

          {error ? <FieldError>{error}</FieldError> : null}

          <div className="flex justify-end gap-2 border-t border-border pt-3">
            <DialogClose render={<Button variant="ghost" type="button" />}>Cancel</DialogClose>
            <Button type="submit" disabled={pending}>
              {pending ? <Loader2 className="size-4 animate-spin" /> : null}
              Save changes
            </Button>
          </div>
        </FieldGroup>
      </form>
    </DialogContent>
  );
}
