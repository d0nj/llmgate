import { cn } from "@/lib/utils";

export function BrandWordmark({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "font-mono text-[16px] leading-none tracking-[-0.02em] text-foreground",
        className,
      )}
    >
      <span className="font-bold">llm</span>
      <span className="font-bold text-primary">:</span>
      <span className="font-medium">gate</span>
    </span>
  );
}
