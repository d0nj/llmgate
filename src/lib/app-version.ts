export const APP_VERSION =
  process.env.NEXT_PUBLIC_APP_VERSION !== undefined && process.env.NEXT_PUBLIC_APP_VERSION.length > 0
    ? process.env.NEXT_PUBLIC_APP_VERSION
    : "dev";

function parseVersionParts(version: string): Array<number> | null {
  const parts = version.split(".");
  const numbers = parts.map((part) => Number.parseInt(part, 10));

  return numbers.length > 0 && numbers.every((number) => Number.isFinite(number) && number >= 0)
    ? numbers
    : null;
}

export function isVersionBehind(running: string, latest: string): boolean {
  const runningParts = parseVersionParts(running);
  const latestParts = parseVersionParts(latest);

  if (runningParts === null || latestParts === null) {
    return false;
  }

  for (let index = 0; index < Math.max(runningParts.length, latestParts.length); index += 1) {
    const current = runningParts[index] ?? 0;
    const next = latestParts[index] ?? 0;

    if (current !== next) {
      return current < next;
    }
  }

  return false;
}
