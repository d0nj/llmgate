import type { ProviderStatus } from "@/src/lib/provider-view";

export const providerStatus: Record<ProviderStatus, { label: string; dot: string }> = {
  "not-connected": { label: "Not connected", dot: "bg-muted-foreground" },
  "no-keys": { label: "No keys", dot: "bg-amber-500" },
  cooling: { label: "Cooling down", dot: "bg-orange-500" },
  ready: { label: "Ready", dot: "bg-emerald-500" },
};
