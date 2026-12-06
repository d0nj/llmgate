export function formatNumber(value: number): string {
  return new Intl.NumberFormat("en-US").format(value);
}

export function formatTokens(value: number): string {
  if (value >= 1_000_000) {return `${Number((value / 1_000_000).toFixed(1))}M`;}

  if (value >= 1000) {return `${Number((value / 1000).toFixed(1))}k`;}

  return formatNumber(value);
}

export function formatTime(ms: number | null): string {
  if (!ms) {return "—";}

  return new Date(ms).toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

export function formatUsd(value: number): string {
  if (!Number.isFinite(value)) {return "—";}

  if (value === 0) {return "$0.00";}

  if (value < 1) {return `$${value.toFixed(3)}`;}

  return `$${value.toFixed(2)}`;
}

export function formatDate(ms: number | null): string {
  if (!ms) {return "—";}

  return new Date(ms).toLocaleDateString("en-US", {
    year: "numeric",
    month: "short",
    day: "numeric",
  });
}
