"use client";

import { useActionState, useEffect } from "react";
import { Loader2, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { syncProviderModels } from "@/src/lib/actions";

export function SyncModelsButton({ providerId, disabled }: { providerId: string; disabled?: boolean }) {
  const [state, action, pending] = useActionState(syncProviderModels, {});

  useEffect(() => {
    if (state.ok) {
      const updates = [
        state.removed ? `${state.removed} removed` : "",
        state.priced ? `${state.priced} prices from models.dev` : "",
        state.scored ? `${state.scored} intelligence scores` : "",
      ].filter(Boolean);

      const description = state.pricingError
        ? "Models updated; prices unchanged because models.dev was unavailable."
        : state.benchmarkError
          ? "Models updated; intelligence scores unchanged."
          : updates.length
            ? `${updates.join(" · ")}.`
            : providerId;

      toast.add({
        title: `${state.count ?? 0} models synced`,
        description,
        type: state.pricingError || state.benchmarkError ? "warning" : "success",
      });
    } else if (state.error) {
      toast.add({ title: "Model sync failed", description: state.error, type: "error" });
    }
  }, [state, providerId]);

  return (
    <form action={action}>
      <input type="hidden" name="provider" value={providerId} />
      <Button
        type="submit"
        variant="outline"
        size="sm"
        disabled={pending || disabled}
        title={disabled ? "Add an API key first" : "Fetch models from the provider"}
      >
        {pending ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
        Sync models
      </Button>
    </form>
  );
}
