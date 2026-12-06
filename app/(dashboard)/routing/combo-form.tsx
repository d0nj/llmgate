"use client";

import { useActionState, useId, useState } from "react";
import type { DragEvent } from "react";
import { ArrowDown, ArrowUp, GripVertical, Loader2, Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldTitle,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import { cn } from "@/lib/utils";
import { saveCombo } from "@/src/lib/actions";
import type { ActionState } from "@/src/lib/actions";
import type { ComboConfig } from "./combo-config";

const strategies = ["ordered", "round-robin", "cheapest", "quality", "fastest", "custom"] as const;

type Strategy = (typeof strategies)[number];

const strategyLabels: Record<Strategy, string> = {
  ordered: "ordered",
  "round-robin": "round-robin",
  cheapest: "cheapest",
  quality: "intelligence",
  fastest: "fastest",
  custom: "custom",
};

const strategyItems = strategies.map((value) => ({ value, label: strategyLabels[value] }));

const sortItems: Array<{ value: string; label: string }> = [
  { value: "keep", label: "Keep order" },
  { value: "price", label: "price" },
  { value: "quality", label: "intelligence" },
  { value: "speed", label: "speed" },
];

function isStrategy(value: string | null | undefined): value is Strategy {
  return strategies.some((item) => item === value);
}

export type ComboModelOption = {
  value: string;
  hint?: string;
};

export type ComboInitial = {
  name: string;
  strategy: string;
  models: Array<string>;
  config: ComboConfig;
};

export function ComboForm({
  modelOptions,
  initial,
  onSaved,
  onCancel,
}: {
  modelOptions: Array<ComboModelOption>;
  initial?: ComboInitial;
  onSaved: () => void;
  onCancel?: () => void;
}) {
  const [strategy, setStrategy] = useState<Strategy>(() =>
    isStrategy(initial?.strategy) ? initial.strategy : "ordered",
  );

  const [models, setModels] = useState<Array<string>>(initial?.models ?? []);
  const [pendingModel, setPendingModel] = useState<string | null>(null);
  const [dragging, setDragging] = useState<number | null>(null);

  const [state, action, pending] = useActionState(
    async (previous: ActionState, formData: FormData) => {
      const next = await saveCombo(previous, formData);

      if (next.ok) {
        toast.add({
          title: initial ? "Combo updated" : "Combo saved",
          type: "success",
        });
        onSaved();
      }

      return next;
    },
    {},
  );

  const id = useId();
  const availableModels = modelOptions.filter((option) => !models.includes(option.value));

  function addModel(model: string) {
    setModels((current) => (current.includes(model) ? current : [...current, model]));
  }

  function addPendingModel() {
    if (pendingModel === null) {
      return;
    }

    addModel(pendingModel);
    setPendingModel(null);
  }

  function removeModel(index: number) {
    setModels((current) => current.filter((_, currentIndex) => currentIndex !== index));
  }

  function moveModel(from: number, to: number) {
    if (to < 0 || to >= models.length || from === to) {
      return;
    }

    setModels((current) => {
      const next = [...current];
      const [model] = next.splice(from, 1);
      next.splice(to, 0, model);

      return next;
    });
  }

  function handleDragStart(event: DragEvent<HTMLLIElement>, index: number) {
    setDragging(index);
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", String(index));
  }

  function handleDrop(event: DragEvent<HTMLLIElement>, index: number) {
    event.preventDefault();

    if (dragging !== null) {
      moveModel(dragging, index);
    }

    setDragging(null);
  }

  return (
    <form action={action}>
      <input type="hidden" name="models" value={models.join(", ")} />

      <FieldGroup>
        <div className="grid gap-4 lg:grid-cols-[1fr_220px]">
          <Field>
            <FieldLabel htmlFor={`${id}-name`}>Name</FieldLabel>
            <Input
              id={`${id}-name`}
              name="name"
              placeholder="smart"
              defaultValue={initial?.name}
              readOnly={Boolean(initial)}
              required
            />
            {initial ? <FieldDescription>The name is fixed while editing.</FieldDescription> : null}
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-strategy`}>Strategy</FieldLabel>
            <Select
              items={strategyItems}
              name="strategy"
              value={strategy}
              onValueChange={(value) => {
                if (isStrategy(value)) {
                  setStrategy(value);
                }
              }}
            >
              <SelectTrigger id={`${id}-strategy`} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {strategyItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        </div>

        <Field>
          <FieldTitle>Models</FieldTitle>
          <FieldDescription>
            Top to bottom is the order the gateway tries. Drag a row or use the arrows to reorder.
          </FieldDescription>

          {models.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border px-3 py-4 text-sm text-muted-foreground">
              No models in this combo yet.
            </div>
          ) : (
            <ol aria-label="Selected models in order" className="space-y-1.5">
              {models.map((model, index) => (
                <li
                  key={model}
                  draggable
                  onDragStart={(event) => handleDragStart(event, index)}
                  onDragOver={(event) => event.preventDefault()}
                  onDrop={(event) => handleDrop(event, index)}
                  onDragEnd={() => setDragging(null)}
                  className={cn(
                    "flex items-center gap-2 rounded-lg border border-border bg-card px-2.5 py-1.5",
                    dragging === index && "opacity-50",
                  )}
                >
                  <GripVertical
                    aria-hidden="true"
                    className="size-3.5 shrink-0 cursor-grab text-muted-foreground"
                  />
                  <span className="w-4 shrink-0 text-right font-mono text-[11px] text-muted-foreground">
                    {index + 1}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-mono text-xs">{model}</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={`Move ${model} up`}
                    disabled={index === 0}
                    onClick={() => moveModel(index, index - 1)}
                  >
                    <ArrowUp className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={`Move ${model} down`}
                    disabled={index === models.length - 1}
                    onClick={() => moveModel(index, index + 1)}
                  >
                    <ArrowDown className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={`Remove ${model}`}
                    onClick={() => removeModel(index)}
                  >
                    <X className="size-3.5" />
                  </Button>
                </li>
              ))}
            </ol>
          )}

          <div className="flex gap-2">
            <Select
              value={pendingModel}
              onValueChange={setPendingModel}
              disabled={availableModels.length === 0}
            >
              <SelectTrigger
                id={`${id}-models`}
                className="min-w-0 flex-1"
                aria-label="Choose a model to add"
              >
                <SelectValue
                  placeholder={availableModels.length === 0 ? "All models added" : "Add a model"}
                />
              </SelectTrigger>
              <SelectContent>
                {availableModels.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    <span className="font-mono text-xs">{option.value}</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button
              type="button"
              variant="outline"
              onClick={addPendingModel}
              disabled={pendingModel === null}
            >
              <Plus className="size-3.5" />
              Add
            </Button>
          </div>
        </Field>

        {strategy === "custom" ? (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <Field>
              <FieldLabel htmlFor={`${id}-min-quality`}>Minimum intelligence</FieldLabel>
              <Input
                id={`${id}-min-quality`}
                name="minQuality"
                placeholder="0"
                inputMode="decimal"
                defaultValue={initial?.config.minQuality ?? ""}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-max-price`}>Maximum blended price</FieldLabel>
              <Input
                id={`${id}-max-price`}
                name="maxBlendedPrice"
                placeholder="0.00"
                inputMode="decimal"
                defaultValue={initial?.config.maxBlendedPrice ?? ""}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-min-context`}>Minimum context window</FieldLabel>
              <Input
                id={`${id}-min-context`}
                name="minContextWindow"
                placeholder="128000"
                inputMode="numeric"
                defaultValue={initial?.config.minContextWindow ?? ""}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-capabilities`}>Capabilities</FieldLabel>
              <Input
                id={`${id}-capabilities`}
                name="capabilities"
                placeholder="tools, vision"
                defaultValue={initial?.config.capabilities?.join(", ") ?? ""}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-sort-by`}>Sort by</FieldLabel>
              <Select
                items={sortItems}
                name="sortBy"
                defaultValue={initial?.config.sortBy || "keep"}
              >
                <SelectTrigger id={`${id}-sort-by`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {sortItems.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field orientation="horizontal">
              <Checkbox
                id={`${id}-sort-desc`}
                name="sortDesc"
                defaultChecked={Boolean(initial?.config.sortDesc)}
              />
              <FieldLabel htmlFor={`${id}-sort-desc`} className="font-normal">
                Price descending
              </FieldLabel>
            </Field>
          </div>
        ) : null}

        {state.error ? <FieldError>{state.error}</FieldError> : null}

        <div className="flex flex-col gap-3 border-t border-border pt-3 sm:flex-row sm:items-center sm:justify-between">
          <FieldDescription>
            {initial
              ? "Saving replaces this combo's order and filters."
              : strategy === "custom"
                ? "Only models passing the filters are tried."
                : "Falls through on account failures."}
          </FieldDescription>
          <div className="flex shrink-0 items-center justify-end gap-2">
            {onCancel ? (
              <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
                Cancel
              </Button>
            ) : null}
            <Button type="submit" disabled={pending}>
              {pending ? <Loader2 className="size-4 animate-spin" /> : null}
              {initial ? "Save changes" : "Save combo"}
            </Button>
          </div>
        </div>
      </FieldGroup>
    </form>
  );
}
