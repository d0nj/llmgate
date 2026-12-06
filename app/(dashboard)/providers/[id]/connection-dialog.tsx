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
import { Textarea } from "@/components/ui/textarea";
import { toast } from "@/components/ui/toast";
import type { ActionState } from "@/src/lib/actions";

type ConnectionAction = (state: ActionState, formData: FormData) => Promise<ActionState>;

export function ConnectionDialog({
  providerId,
  name,
  action,
  connected,
}: {
  providerId: string;
  name: string;
  action: ConnectionAction;
  connected: boolean;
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
          <Button size="sm">
            <Plus className="size-3.5" />
            {connected ? "Add keys" : "Connect"}
          </Button>
        }
      />
      <ConnectionDialogContent
        key={session}
        providerId={providerId}
        name={name}
        action={action}
        connected={connected}
        onDone={() => setOpen(false)}
      />
    </Dialog>
  );
}

function ConnectionDialogContent({
  providerId,
  name,
  action,
  connected,
  onDone,
}: {
  providerId: string;
  name: string;
  action: ConnectionAction;
  connected: boolean;
  onDone: () => void;
}) {
  const [state, formAction, pending] = useActionState(
    async (previous: ActionState, formData: FormData) => {
      const next = await action(previous, formData);

      if (next.ok) {
        toast.add({
          title: connected ? "Keys added" : "Provider connected",
          description: next.count ? `${next.count} key${next.count === 1 ? "" : "s"} · ${name}` : name,
          type: "success",
        });
        onDone();
      }

      return next;
    },
    {},
  );

  const id = useId();

  return (
    <DialogContent className="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{connected ? `Add keys to ${name}` : `Connect ${name}`}</DialogTitle>
        <DialogDescription>One API key per line. Duplicate keys are ignored.</DialogDescription>
      </DialogHeader>

      <form action={formAction}>
        <input type="hidden" name="provider" value={providerId} />
        <FieldGroup>
          <Field>
            <FieldLabel htmlFor={id}>API keys</FieldLabel>
            <Textarea
              id={id}
              name="keys"
              rows={5}
              placeholder={"sk-...\nsk-..."}
              autoComplete="off"
              spellCheck={false}
              required
              className="font-mono text-xs"
            />
          </Field>

          {state.error ? <FieldError>{state.error}</FieldError> : null}

          <div className="flex justify-end gap-2 border-t border-border pt-3">
            <DialogClose render={<Button variant="ghost" type="button" />}>Cancel</DialogClose>
            <Button type="submit" disabled={pending}>
              {pending ? <Loader2 className="size-4 animate-spin" /> : null}
              {connected ? "Add keys" : "Connect"}
            </Button>
          </div>
        </FieldGroup>
      </form>
    </DialogContent>
  );
}
