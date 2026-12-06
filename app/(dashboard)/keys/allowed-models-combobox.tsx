"use client";

import { useId, useState } from "react";
import { Combobox } from "@base-ui/react/combobox";
import { Check, ChevronDown, X } from "lucide-react";
import { Field, FieldLabel } from "@/components/ui/field";
import { cn } from "@/lib/utils";

export type AllowedModelOption = {
  value: string;
  label: string;
  hint?: string;
};

export function AllowedModelsCombobox({
  options,
  initialValues,
  className,
}: {
  options: Array<AllowedModelOption>;
  initialValues?: Array<string>;
  className?: string;
}) {
  const id = useId();
  const [selected, setSelected] = useState<Array<AllowedModelOption>>(() =>
    (initialValues ?? []).map(
      (value) => options.find((option) => option.value === value) ?? { value, label: value },
    ),
  );

  return (
    <Field className={className}>
      <FieldLabel htmlFor={id}>Allowed models</FieldLabel>
      <Combobox.Root
        items={options}
        multiple
        value={selected}
        onValueChange={setSelected}
        itemToStringLabel={(item) => item.label}
        itemToStringValue={(item) => item.value}
        isItemEqualToValue={(a, b) => a.value === b.value}
      >
        <Combobox.InputGroup className="flex min-h-8 w-full flex-wrap items-center gap-1 rounded-lg border border-input bg-transparent px-2 py-1 transition-colors focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50">
          <Combobox.Value>
            {(value: Array<AllowedModelOption>) => (
              <Combobox.Chips className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                {value.map((item) => (
                  <Combobox.Chip
                    key={item.value}
                    className="flex max-w-full items-center gap-1 rounded-md bg-secondary px-1.5 py-0.5 font-mono text-[11px] text-secondary-foreground"
                  >
                    <span className="truncate">{item.value}</span>
                    <Combobox.ChipRemove
                      type="button"
                      aria-label={`Remove ${item.value}`}
                      className="rounded-sm p-0.5 text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
                    >
                      <X className="size-3" />
                    </Combobox.ChipRemove>
                  </Combobox.Chip>
                ))}
                <Combobox.Input
                  id={id}
                  placeholder={value.length === 0 ? "All models" : ""}
                  className="h-6 min-w-24 flex-1 border-0 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
                />
              </Combobox.Chips>
            )}
          </Combobox.Value>
          <Combobox.Trigger
            type="button"
            aria-label="Show models"
            className="shrink-0 rounded-sm p-0.5 text-muted-foreground transition-colors hover:text-foreground"
          >
            <ChevronDown className="size-4" />
          </Combobox.Trigger>
        </Combobox.InputGroup>

        <Combobox.Portal>
          <Combobox.Positioner sideOffset={4} className="isolate z-50">
            <Combobox.Popup className="max-h-72 w-(--anchor-width) overflow-y-auto rounded-lg bg-popover p-1 text-popover-foreground shadow-md ring-1 ring-foreground/10">
              <Combobox.Empty className="px-2 py-2 text-xs text-muted-foreground">
                No models found.
              </Combobox.Empty>
              <Combobox.List>
                {(item: AllowedModelOption) => (
                  <Combobox.Item
                    key={item.value}
                    value={item}
                    className={cn(
                      "flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-sm outline-none select-none",
                      "data-highlighted:bg-accent data-highlighted:text-accent-foreground",
                    )}
                  >
                    <Combobox.ItemIndicator className="shrink-0">
                      <Check className="size-3.5" />
                    </Combobox.ItemIndicator>
                    <span className="min-w-0 flex-1 truncate font-mono text-xs">{item.value}</span>
                    {item.hint ? (
                      <span className="max-w-40 shrink-0 truncate text-[11px] text-muted-foreground">
                        {item.hint}
                      </span>
                    ) : null}
                  </Combobox.Item>
                )}
              </Combobox.List>
            </Combobox.Popup>
          </Combobox.Positioner>
        </Combobox.Portal>
      </Combobox.Root>

      {selected.map((item) => (
        <input key={item.value} type="hidden" name="allowedModels" value={item.value} />
      ))}
    </Field>
  );
}
