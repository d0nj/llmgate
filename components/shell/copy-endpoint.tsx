"use client";

import { useSyncExternalStore } from "react";
import { Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";

function subscribe(): () => void {
  return () => {};
}

function getEndpoint(): string {
  return `${window.location.origin}/v1`;
}

export function CopyEndpoint({ compact = false, origin }: { compact?: boolean; origin?: string }) {
  const serverEndpoint = origin ? `${origin}/v1` : "/v1";
  const endpoint = useSyncExternalStore(subscribe, getEndpoint, () => serverEndpoint);

  async function copy() {
    try {
      await navigator.clipboard.writeText(endpoint);
      toast.add({ title: "Endpoint copied", description: endpoint, type: "success" });
    } catch {
      toast.add({ title: "Copy failed", description: endpoint, type: "error" });
    }
  }

  if (compact) {
    return (
      <Button
        type="button"
        variant="outline"
        onClick={() => void copy()}
        aria-label="Copy API endpoint"
        title={`Copy ${endpoint}`}
        className="max-w-[260px] justify-start gap-2 rounded-lg bg-card px-2.5 font-mono text-[11px] font-normal text-foreground hover:border-input hover:bg-card"
      >
        <span className="hidden min-w-0 truncate md:block">{endpoint}</span>
        <Copy className="size-3.5 shrink-0 text-muted-foreground" />
      </Button>
    );
  }

  return (
    <Button
      type="button"
      variant="outline"
      onClick={() => void copy()}
      className="h-auto w-full justify-start gap-2.5 rounded-lg bg-card px-3 py-2.5 text-left font-normal hover:border-input hover:bg-card"
    >
      <span className="min-w-0 flex-1">
        <span className="block text-[9.5px] font-semibold uppercase tracking-[0.1em] text-muted-foreground">
          API endpoint
        </span>
        <span className="mt-0.5 block truncate font-mono text-[11px] text-foreground">{endpoint}</span>
      </span>
      <Copy className="size-3.5 shrink-0 text-muted-foreground" />
    </Button>
  );
}
