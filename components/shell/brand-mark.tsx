import { cn } from "@/lib/utils";

export function BrandMark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 64 64"
      className={cn("size-7 shrink-0", className)}
      fill="currentColor"
      aria-hidden="true"
      focusable="false"
    >
      <path d="M8 12H16V44H28V52H8Z" />
      <rect className="fill-primary" x="20" y="12" width="8" height="28" />
      <path d="M56 12H32V52H56V28H44V36H48V44H40V20H56Z" />
    </svg>
  );
}
