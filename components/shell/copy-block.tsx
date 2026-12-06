"use client";

import { Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";

export function CopyBlock({ code, label = "Copy" }: { code: string; label?: string }) {
  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      toast.add({ title: "Copied", description: label, type: "success" });
    } catch {
      toast.add({ title: "Copy failed", description: label, type: "error" });
    }
  }

  return (
    <div className="relative rounded-lg border border-border bg-muted/40">
      <Button
        variant="outline"
        size="xs"
        className="absolute top-2 right-2 bg-card"
        onClick={() => void copy()}
        aria-label={`Copy ${label}`}
      >
        <Copy className="size-3" />
        Copy
      </Button>
      <pre className="code-block overflow-x-auto p-4 pr-24 text-foreground">{code.trim()}</pre>
    </div>
  );
}
