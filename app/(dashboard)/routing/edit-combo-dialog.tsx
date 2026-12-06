"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { ComboForm } from './combo-form';
import type { ComboInitial, ComboModelOption } from './combo-form';

export function EditComboDialog({
  initial,
  modelOptions,
}: {
  initial: ComboInitial;
  modelOptions: Array<ComboModelOption>;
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
          <Button variant="outline" size="xs" aria-label={`Edit ${initial.name}`}>
            Edit
          </Button>
        }
      />
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>Edit combo</DialogTitle>
          <DialogDescription>
            Reorder {initial.name}, change its strategy, or edit its filters.
          </DialogDescription>
        </DialogHeader>
        <ComboForm
          key={session}
          initial={initial}
          modelOptions={modelOptions}
          onSaved={() => setOpen(false)}
          onCancel={() => setOpen(false)}
        />
      </DialogContent>
    </Dialog>
  );
}
