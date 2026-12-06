const DAY_FORMATTER = new Intl.DateTimeFormat("en-US", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});

function formatPart(parts: Array<Intl.DateTimeFormatPart>, type: Intl.DateTimeFormatPartTypes): string {
  return parts.find((part) => part.type === type)?.value ?? "";
}

export function usageDayKey(epochMs: number): string {
  const parts = DAY_FORMATTER.formatToParts(epochMs);

  return `${formatPart(parts, "year")}-${formatPart(parts, "month")}-${formatPart(parts, "day")}`;
}

export function addDaysToDayKey(key: string, days: number): string {
  const [year, month, day] = key.split("-").map(Number);

  return new Date(Date.UTC(year, month - 1, day + days)).toISOString().slice(0, 10);
}

export function dayKeysBetween(start: string, end: string): Array<string> {
  const keys: Array<string> = [];

  for (let key = start; key <= end; key = addDaysToDayKey(key, 1)) {
    keys.push(key);
  }

  return keys;
}

export function localDayStart(key: string): number {
  const [year, month, day] = key.split("-").map(Number);

  return new Date(year, month - 1, day).getTime();
}

export function dayLabel(key: string): string {
  const [year, month, day] = key.split("-").map(Number);

  return new Date(year, month - 1, day).toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
  });
}

export function hourLabel(epochMs: number): string {
  return new Date(epochMs).toLocaleTimeString("en-US", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}
