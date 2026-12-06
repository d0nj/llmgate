"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { Boxes, ChevronRight, KeyRound, Plug, Plus, Search } from "lucide-react";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { ProviderLogo } from "@/components/provider-logo";
import { cn } from "@/lib/utils";
import { providerIcons } from "@/src/lib/provider-icons";
import type { ProviderCategory } from "@/src/lib/provider-presets";
import type { ProviderView } from "@/src/lib/provider-view";
import { CustomProviderDialog } from "./custom-provider-dialog";
import { providerStatus } from "./provider-status";

const categories: Array<{ id: ProviderCategory | "all"; label: string }> = [
  { id: "all", label: "All" },
  { id: "frontier", label: "Frontier" },
  { id: "gateway", label: "Gateways" },
  { id: "fast", label: "Fast inference" },
  { id: "open", label: "Open models" },
];

function ConnectedCard({ provider }: { provider: ProviderView }) {
  const status = providerStatus[provider.status];
  const icon = providerIcons.get(provider.id);

  return (
    <Link href={`/providers/${provider.id}`} className="group block min-w-0">
      <div className="flex items-center gap-4 rounded-2xl border border-border bg-card px-4 py-3.5 transition-colors group-hover:border-primary/30 group-hover:bg-secondary/20">
        <ProviderLogo name={provider.name} color={provider.color} src={icon?.src} tint={icon?.tint} size={44} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <p className="truncate text-sm font-semibold">{provider.name}</p>
            <span className={cn("size-1.5 shrink-0 rounded-full", status.dot)} />
            <span className="shrink-0 text-[11px] text-muted-foreground">{status.label}</span>
          </div>
          <p className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{provider.baseUrl}</p>
        </div>
        <div className="hidden items-center gap-4 text-xs text-muted-foreground sm:flex">
          <span className="flex items-center gap-1.5">
            <KeyRound className="size-3.5" />
            {provider.keyCount} key{provider.keyCount === 1 ? "" : "s"}
          </span>
          <span className="flex items-center gap-1.5">
            <Boxes className="size-3.5" />
            {provider.modelCount} model{provider.modelCount === 1 ? "" : "s"}
          </span>
        </div>
        <ChevronRight className="size-4 shrink-0 text-muted-foreground/40 transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
      </div>
    </Link>
  );
}

function DirectoryCard({ provider }: { provider: ProviderView }) {
  const icon = providerIcons.get(provider.id);

  return (
    <Link href={`/providers/${provider.id}`} className="group min-w-0">
      <div className="flex h-full items-center gap-3 rounded-xl border border-border bg-card px-3 py-2.5 transition-colors group-hover:border-primary/40 group-hover:bg-secondary/30">
        <ProviderLogo name={provider.name} color={provider.color} src={icon?.src} tint={icon?.tint} size={32} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-medium">{provider.name}</p>
          <p className="text-[11px] text-muted-foreground">
            {provider.modelCount} model{provider.modelCount === 1 ? "" : "s"}
          </p>
        </div>
        <Plus className="size-3.5 shrink-0 text-muted-foreground/30 transition-colors group-hover:text-primary" />
      </div>
    </Link>
  );
}

export function ProviderCatalog({ providers }: { providers: Array<ProviderView> }) {
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState<ProviderCategory | "all">("all");
  const needle = query.trim().toLowerCase();

  const matches = useMemo(
    () =>
      providers
        .filter((provider) => provider.name.toLowerCase().includes(needle))
        .sort((a, b) => a.name.localeCompare(b.name)),
    [providers, needle],
  );

  const configured = matches.filter((provider) => provider.connected);
  const available = matches.filter((provider) => !provider.connected);
  const visible = category === "all" ? available : available.filter((provider) => provider.category === category);
  const availableByCategory = providers.filter((provider) => !provider.connected);

  return (
    <div className="space-y-10">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <InputGroup className="w-full bg-card sm:max-w-xs">
          <InputGroupAddon>
            <Search />
          </InputGroupAddon>
          <InputGroupInput
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search providers"
            aria-label="Search providers"
          />
        </InputGroup>
        <CustomProviderDialog />
      </div>

      <section className="space-y-3">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className="text-base font-semibold tracking-tight">Connected</h2>
          <span className="text-xs tabular-nums text-muted-foreground">
            {configured.length} of {providers.length}
          </span>
        </div>

        {configured.length === 0 ? (
          <div className="flex items-center gap-3 rounded-2xl border border-dashed border-border bg-secondary/20 px-4 py-4">
            <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-secondary">
              <Plug className="size-4 text-muted-foreground" />
            </span>
            <div>
              <p className="text-sm font-medium">No providers connected</p>
              <p className="text-xs text-muted-foreground">
                Pick one from the directory, or add a custom endpoint.
              </p>
            </div>
          </div>
        ) : (
          <div className="space-y-2">
            {configured.map((provider) => (
              <ConnectedCard key={provider.id} provider={provider} />
            ))}
          </div>
        )}
      </section>

      <section className="space-y-4">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <h2 className="text-base font-semibold tracking-tight">Directory</h2>
          <div className="flex flex-wrap gap-1">
            {categories.map((item) => {
              const count =
                item.id === "all"
                  ? availableByCategory.length
                  : availableByCategory.filter((provider) => provider.category === item.id).length;

              return (
                <Button
                  key={item.id}
                  type="button"
                  size="xs"
                  variant={category === item.id ? "default" : "outline"}
                  onClick={() => setCategory(item.id)}
                  aria-pressed={category === item.id}
                  className="rounded-full"
                >
                  {item.label}
                  <span className={cn("tabular-nums", category === item.id ? "opacity-60" : "opacity-50")}>
                    {count}
                  </span>
                </Button>
              );
            })}
          </div>
        </div>

        {visible.length > 0 ? (
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
            {visible.map((provider) => (
              <DirectoryCard key={provider.id} provider={provider} />
            ))}
          </div>
        ) : (
          <div className="rounded-xl border border-dashed border-border px-4 py-10 text-center">
            <p className="text-sm font-medium">No providers found</p>
            <p className="mt-1 text-xs text-muted-foreground">
              {needle ? `Nothing matches “${query.trim()}”.` : "Everything in this category is already connected."}
            </p>
          </div>
        )}
      </section>
    </div>
  );
}
