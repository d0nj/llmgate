"use client";

import { Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";

export function CopyModelId({ id }: { id: string }) {
  async function copy() {
    try {
      await navigator.clipboard.writeText(id);
      toast.add({ title: "Model copied", description: id, type: "success" });
    } catch {
      toast.add({ title: "Copy failed", description: id, type: "error" });
    }
  }

  return (
    <Button
      variant="ghost"
      size="icon-xs"
      onClick={() => void copy()}
      aria-label={`Copy ${id}`}
      title={`Copy ${id}`}
      className="shrink-0 text-muted-foreground"
    >
      <Copy />
    </Button>
  );
}
