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
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { saveCustomProvider } from "@/src/lib/actions";

const formats = ["chat", "responses", "claude"] as const;

type Format = (typeof formats)[number];

function isFormat(value: string | null | undefined): value is Format {
  return formats.some((item) => item === value);
}

const formatLabels: Record<Format, string> = {
  chat: "OpenAI Chat Completions",
  responses: "OpenAI Responses",
  claude: "Anthropic Messages",
};

const formatPaths: Record<Format, string> = {
  chat: "/chat/completions",
  responses: "/responses",
  claude: "/messages",
};

const formatItems = formats.map((value) => ({ value, label: formatLabels[value] }));

export function CustomProviderDialog() {
  const [state, action, pending] = useActionState(saveCustomProvider, {});
  const [format, setFormat] = useState<Format>("chat");
  const id = useId();

  return (
    <Dialog>
      <DialogTrigger
        render={
          <Button variant="outline" size="sm">
            <Plus className="size-3.5" />
            Custom endpoint
          </Button>
        }
      />
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Custom endpoint</DialogTitle>
          <DialogDescription>
            Add the endpoint now; you can add a key and sync models on the next page.
          </DialogDescription>
        </DialogHeader>

        <form action={action}>
          <FieldGroup>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-name`}>Name</FieldLabel>
                <Input id={`${id}-name`} name="name" placeholder="My endpoint" required />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-prefix`}>Model prefix</FieldLabel>
                <Input id={`${id}-prefix`} name="prefix" placeholder="my-endpoint" required />
                <FieldDescription>Used in model IDs.</FieldDescription>
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor={`${id}-format`}>API format</FieldLabel>
              <Select
                items={formatItems}
                name="format"
                value={format}
                onValueChange={(value) => {
                  if (isFormat(value)) {
                    setFormat(value);
                  }
                }}
              >
                <SelectTrigger id={`${id}-format`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {formatItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field>
              <FieldLabel htmlFor={`${id}-base-url`}>Base URL</FieldLabel>
              <Input
                id={`${id}-base-url`}
                name="baseUrl"
                placeholder="https://api.example.com/v1"
                required
              />
              <FieldDescription>
                We append <code className="font-mono">{formatPaths[format]}</code> automatically.
              </FieldDescription>
            </Field>

            {state.error ? <FieldError>{state.error}</FieldError> : null}

            <div className="flex justify-end gap-2 border-t border-border pt-3">
              <DialogClose render={<Button variant="ghost" type="button" />}>Cancel</DialogClose>
              <Button type="submit" disabled={pending}>
                {pending ? <Loader2 className="size-4 animate-spin" /> : null}
                Add provider
              </Button>
            </div>
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  );
}
