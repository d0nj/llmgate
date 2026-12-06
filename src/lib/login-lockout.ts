import { isIP } from "node:net";

type LoginRecord = {
  fails: number;
  lockUntil: number;
  lockLevel: number;
  lastFailureAt: number;
};

const MAX_FAILURES = 5;
const LOCK_STEPS_MS = [30_000, 120_000, 600_000, 1_800_000];
const FAILURE_WINDOW_MS = 60 * 60 * 1000;
const MAX_BUCKETS = 1024;
const MAX_UNKNOWN_DELAY_MS = 5000;

const buckets = new Map<string, LoginRecord>();
let unknownFailures = 0;
let unknownLastFailureAt = 0;

function isExpired(record: LoginRecord, now: number): boolean {
  return record.lockUntil <= now && now - record.lastFailureAt > FAILURE_WINDOW_MS;
}

function evict(now: number): void {
  if (buckets.size <= MAX_BUCKETS) {
    return;
  }

  for (const [key, record] of buckets) {
    if (isExpired(record, now)) {
      buckets.delete(key);
    }

    if (buckets.size <= MAX_BUCKETS) {
      return;
    }
  }

  while (buckets.size > MAX_BUCKETS) {
    const oldest = buckets.keys().next().value;

    if (oldest === undefined) {
      return;
    }

    buckets.delete(oldest);
  }
}

export function loginAddress(requestHeaders: Headers, trustProxy: boolean): string {
  if (!trustProxy) {
    return "";
  }

  const forwarded = requestHeaders.get("x-forwarded-for");

  if (!forwarded) {
    return "";
  }

  const entries = forwarded.split(",");

  for (let index = entries.length - 1; index >= 0; index -= 1) {
    const entry = entries[index].trim();

    if (entry) {
      return isIP(entry) === 0 ? "" : entry;
    }
  }

  return "";
}

export function lockRemaining(key: string): number {
  if (!key) {
    return 0;
  }

  const record = buckets.get(key);

  if (!record) {
    return 0;
  }

  const now = Date.now();

  if (record.lockUntil > now) {
    return record.lockUntil - now;
  }

  if (isExpired(record, now)) {
    buckets.delete(key);
  }

  return 0;
}

export function recordFailure(key: string): number {
  if (!key) {
    unknownFailures += 1;
    unknownLastFailureAt = Date.now();

    return 0;
  }

  const now = Date.now();
  const current = buckets.get(key);
  const record =
    current && !isExpired(current, now)
      ? current
      : { fails: 0, lockUntil: 0, lockLevel: 0, lastFailureAt: 0 };

  buckets.delete(key);
  record.fails += 1;
  record.lastFailureAt = now;

  let remaining = MAX_FAILURES - record.fails;

  if (record.fails >= MAX_FAILURES) {
    const step = LOCK_STEPS_MS[Math.min(record.lockLevel, LOCK_STEPS_MS.length - 1)];

    record.lockUntil = now + step;
    record.lockLevel += 1;
    record.fails = 0;
    remaining = 0;
  }

  buckets.set(key, record);
  evict(now);

  return remaining;
}

export function resetFailures(key: string): void {
  if (key) {
    buckets.delete(key);
  }
}

export function unknownDelayMs(): number {
  if (unknownFailures === 0) {
    return 0;
  }

  if (Date.now() - unknownLastFailureAt > FAILURE_WINDOW_MS) {
    resetUnknown();

    return 0;
  }

  return Math.min(1000 * 2 ** (unknownFailures - 1), MAX_UNKNOWN_DELAY_MS);
}

export function resetUnknown(): void {
  unknownFailures = 0;
  unknownLastFailureAt = 0;
}
