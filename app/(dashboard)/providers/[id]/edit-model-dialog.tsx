"use client";

import { useActionState, useId, useState } from "react";
import { Loader2, Pencil } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
  FieldTitle,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import { formatNumber } from "@/src/lib/format";
import type { ProviderConfigModel } from "@/src/lib/provider-config";
import { updateModel } from "@/src/lib/actions";
import type { ActionState } from "@/src/lib/actions";

const targetFormats = [
  { value: "inherit", label: "Inherit provider" },
  { value: "openai", label: "OpenAI Chat" },
  { value: "claude", label: "Anthropic Messages" },
  { value: "gemini", label: "Gemini" },
  { value: "openai-responses", label: "OpenAI Responses" },
];

const capabilityOptions = [
  { value: "tools", label: "Tools" },
  { value: "vision", label: "Vision" },
  { value: "reasoning", label: "Reasoning" },
];

export function EditModelDialog({
  providerId,
  model,
}: {
  providerId: string;
  model: ProviderConfigModel;
}) {
  const [open, setOpen] = useState(false);
  const [lock, setLock] = useState(model.manualOverride ?? true);
  const [capabilities, setCapabilities] = useState<Array<string>>(model.capabilities ?? []);

  const [state, action, pending] = useActionState(
    async (previous: ActionState, formData: FormData) => {
      const next = await updateModel(previous, formData);

      if (next.ok) {
        toast.add({ title: "Model updated", description: model.id, type: "success" });
        setOpen(false);
      } else if (next.error) {
        toast.add({ title: "Update failed", description: next.error, type: "error" });
      }

      return next;
    },
    {},
  );

  const id = useId();

  function handleOpenChange(next: boolean) {
    if (next) {
      setLock(model.manualOverride ?? true);
      setCapabilities(model.capabilities ?? []);
    }

    setOpen(next);
  }

  function toggleCapability(value: string) {
    setCapabilities((current) =>
      current.includes(value) ? current.filter((item) => item !== value) : [...current, value],
    );
  }

  const knownCapabilities = new Set(capabilityOptions.map((option) => option.value));
  const extraCapabilities = capabilities.filter((capability) => !knownCapabilities.has(capability));

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <Button variant="ghost" size="icon-xs" aria-label={`Edit ${model.id}`} title="Edit model">
            <Pencil />
          </Button>
        }
      />
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Edit model</DialogTitle>
          <DialogDescription>
            Prices are USD per 1M tokens. Upstream ID overrides the model name sent to the provider.
          </DialogDescription>
        </DialogHeader>

        <form action={action}>
          <input type="hidden" name="provider" value={providerId} />
          <input type="hidden" name="id" value={model.id} />

          <FieldGroup>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-model-id`}>Model ID</FieldLabel>
                <Input id={`${id}-model-id`} value={model.id} disabled />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-name`}>Display name</FieldLabel>
                <Input id={`${id}-name`} name="name" defaultValue={model.name || model.id} />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-upstream-id`}>Upstream ID</FieldLabel>
                <Input
                  id={`${id}-upstream-id`}
                  name="upstreamId"
                  defaultValue={model.upstreamId ?? ""}
                  placeholder="Same as model ID"
                />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-format`}>Upstream format</FieldLabel>
                <Select
                  items={targetFormats}
                  name="targetFormat"
                  defaultValue={model.targetFormat || "inherit"}
                >
                  <SelectTrigger id={`${id}-format`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {targetFormats.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-3">
              <Field>
                <FieldLabel htmlFor={`${id}-input-price`}>Input price</FieldLabel>
                <Input
                  id={`${id}-input-price`}
                  name="inputPrice"
                  defaultValue={model.inputPrice ?? ""}
                  placeholder="0.00"
                  inputMode="decimal"
                />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-output-price`}>Output price</FieldLabel>
                <Input
                  id={`${id}-output-price`}
                  name="outputPrice"
                  defaultValue={model.outputPrice ?? ""}
                  placeholder="0.00"
                  inputMode="decimal"
                />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-cached-price`}>Cached price</FieldLabel>
                <Input
                  id={`${id}-cached-price`}
                  name="cachedInputPrice"
                  defaultValue={model.cachedInputPrice ?? ""}
                  placeholder="0.00"
                  inputMode="decimal"
                />
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-context-window`}>Context window</FieldLabel>
                <Input
                  id={`${id}-context-window`}
                  name="contextWindow"
                  defaultValue={model.contextWindow ?? ""}
                  placeholder="128000"
                  inputMode="numeric"
                />
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-max-output`}>Max output tokens</FieldLabel>
                <Input
                  id={`${id}-max-output`}
                  name="maxOutputTokens"
                  defaultValue={model.maxOutputTokens ?? ""}
                  placeholder="16384"
                  inputMode="numeric"
                />
              </Field>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-intelligence`}>Intelligence index</FieldLabel>
                <Input
                  id={`${id}-intelligence`}
                  name="intelligenceIndex"
                  defaultValue={model.intelligenceIndex ?? ""}
                  placeholder="0–100"
                  inputMode="decimal"
                />
                <FieldDescription>Artificial Analysis Intelligence Index.</FieldDescription>
              </Field>
              <Field>
                <FieldTitle>Output speed</FieldTitle>
                <div className="flex h-8 items-center rounded-lg border border-border bg-secondary/40 px-2.5 font-mono text-xs">
                  {model.speed ? `${formatNumber(model.speed)} tok/s` : "Not synced"}
                </div>
                <FieldDescription>Measured by Artificial Analysis.</FieldDescription>
              </Field>
            </div>

            <FieldSet>
              <FieldLegend variant="label">Capabilities</FieldLegend>
              <div className="grid gap-3 sm:grid-cols-3">
                {capabilityOptions.map((option) => (
                  <Field
                    key={option.value}
                    orientation="horizontal"
                    className="rounded-lg border border-border px-3 py-2"
                  >
                    <Checkbox
                      id={`${id}-capability-${option.value}`}
                      name="capabilities"
                      value={option.value}
                      checked={capabilities.includes(option.value)}
                      onCheckedChange={() => toggleCapability(option.value)}
                    />
                    <FieldLabel
                      htmlFor={`${id}-capability-${option.value}`}
                      className="font-normal"
                    >
                      {option.label}
                    </FieldLabel>
                  </Field>
                ))}
              </div>
              {extraCapabilities.map((capability) => (
                <input key={capability} type="hidden" name="capabilities" value={capability} />
              ))}
            </FieldSet>

            <Field
              orientation="horizontal"
              className="rounded-lg border border-border bg-secondary/30 px-3 py-2.5"
            >
              <Checkbox
                id={`${id}-lock`}
                name="lock"
                checked={lock}
                onCheckedChange={setLock}
                className="mt-0.5"
              />
              <FieldContent>
                <FieldLabel htmlFor={`${id}-lock`}>Lock against model sync</FieldLabel>
                <FieldDescription>
                  Keep these values when models.dev syncs this provider.
                </FieldDescription>
              </FieldContent>
            </Field>

            {state.error ? <FieldError>{state.error}</FieldError> : null}

            <div className="flex justify-end gap-2 border-t border-border pt-3">
              <DialogClose render={<Button variant="ghost" type="button" />}>Cancel</DialogClose>
              <Button type="submit" disabled={pending}>
                {pending ? <Loader2 className="size-4 animate-spin" /> : null}
                Save model
              </Button>
            </div>
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  );
}
