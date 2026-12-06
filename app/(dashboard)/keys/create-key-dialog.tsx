"use client";

import { useActionState, useId, useState } from "react";
import { Loader2, Plus } from "lucide-react";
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
import { CopyBlock } from "@/components/shell/copy-block";
import { createClientKey } from "@/src/lib/actions";
import { AllowedModelsCombobox } from "./allowed-models-combobox";
import type { AllowedModelOption } from "./allowed-models-combobox";

const expiryItems: Array<{ value: string; label: string }> = [
  { value: "never", label: "Never" },
  { value: "30d", label: "30 days" },
  { value: "90d", label: "90 days" },
  { value: "1y", label: "1 year" },
];

export function CreateKeyDialog({ modelOptions }: { modelOptions: Array<AllowedModelOption> }) {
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
          <Button size="sm">
            <Plus className="size-3.5" />
            Create key
          </Button>
        }
      />
      <CreateKeyDialogContent key={session} modelOptions={modelOptions} />
    </Dialog>
  );
}

function CreateKeyDialogContent({ modelOptions }: { modelOptions: Array<AllowedModelOption> }) {
  const [state, action, pending] = useActionState(createClientKey, {});
  const id = useId();

  if (state.key) {
    return (
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Client key created</DialogTitle>
          <DialogDescription>Copy this key now. It will not be shown again.</DialogDescription>
        </DialogHeader>
        <CopyBlock code={state.key} label="Client key" />
        <div className="flex justify-end border-t border-border pt-3">
          <DialogClose render={<Button type="button" />}>Done</DialogClose>
        </div>
      </DialogContent>
    );
  }

  return (
    <DialogContent className="sm:max-w-xl">
      <DialogHeader>
        <DialogTitle>Create key</DialogTitle>
        <DialogDescription>
          Scope access and set optional limits. The key is shown once and stored hashed.
        </DialogDescription>
      </DialogHeader>

      <form action={action}>
        <FieldGroup>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field className="sm:col-span-2">
              <FieldLabel htmlFor={`${id}-name`}>Name</FieldLabel>
              <Input id={`${id}-name`} name="name" placeholder="Production" required />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-expiry`}>Expires</FieldLabel>
              <Select items={expiryItems} name="expiresIn" defaultValue="never">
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

          <AllowedModelsCombobox options={modelOptions} />

          <div className="grid gap-4 sm:grid-cols-3">
            <Field>
              <FieldLabel htmlFor={`${id}-budget`}>Monthly budget</FieldLabel>
              <Input
                id={`${id}-budget`}
                name="monthlyBudgetUsd"
                placeholder="USD"
                inputMode="decimal"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-rpm`}>Requests / minute</FieldLabel>
              <Input id={`${id}-rpm`} name="rpmLimit" placeholder="Unlimited" inputMode="numeric" />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-tpm`}>Tokens / minute</FieldLabel>
              <Input id={`${id}-tpm`} name="tpmLimit" placeholder="Unlimited" inputMode="numeric" />
            </Field>
          </div>

          {state.error ? <FieldError>{state.error}</FieldError> : null}

          <div className="flex justify-end gap-2 border-t border-border pt-3">
            <DialogClose render={<Button variant="ghost" type="button" />}>Cancel</DialogClose>
            <Button type="submit" disabled={pending}>
              {pending ? <Loader2 className="size-4 animate-spin" /> : null}
              Create key
            </Button>
          </div>
        </FieldGroup>
      </form>
    </DialogContent>
  );
}
