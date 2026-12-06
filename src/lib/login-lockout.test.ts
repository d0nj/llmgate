import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  lockRemaining,
  loginAddress,
  recordFailure,
  resetFailures,
  resetUnknown,
  unknownDelayMs,
} from "./login-lockout";

const NOW = 1_800_000_000_000;

function forwardedFor(value: string): Headers {
  return new Headers({ "x-forwarded-for": value });
}

function lock(key: string): void {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    recordFailure(key);
  }
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(NOW);
  resetUnknown();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("loginAddress", () => {
  it("uses the last forwarded hop and rejects invalid addresses", () => {
    expect(loginAddress(forwardedFor("203.0.113.7, 10.1.2.3"), true)).toBe("10.1.2.3");
    expect(loginAddress(forwardedFor("203.0.113.7, 10.1.2.3, "), true)).toBe("10.1.2.3");
    expect(loginAddress(forwardedFor("203.0.113.7, ::1"), true)).toBe("::1");
    expect(loginAddress(forwardedFor("203.0.113.7, spoofed"), true)).toBe("");
    expect(loginAddress(forwardedFor("203.0.113.7:443"), true)).toBe("");
  });

  it("ignores forwarding headers unless the proxy is trusted", () => {
    const requestHeaders = forwardedFor("203.0.113.7");

    expect(loginAddress(requestHeaders, false)).toBe("");
    expect(loginAddress(new Headers(), true)).toBe("");
  });
});

describe("lockout buckets", () => {
  it("locks after five failures and escalates the lock", () => {
    const key = "198.51.100.1";

    for (let attempt = 1; attempt <= 4; attempt += 1) {
      expect(recordFailure(key)).toBe(5 - attempt);
      expect(lockRemaining(key)).toBe(0);
    }

    expect(recordFailure(key)).toBe(0);
    expect(lockRemaining(key)).toBe(30_000);

    vi.setSystemTime(NOW + 30_000);
    expect(lockRemaining(key)).toBe(0);
    lock(key);
    expect(lockRemaining(key)).toBe(120_000);

    vi.setSystemTime(NOW + 30_000 + 120_000);
    expect(lockRemaining(key)).toBe(0);
    lock(key);
    expect(lockRemaining(key)).toBe(600_000);

    vi.setSystemTime(NOW + 30_000 + 120_000 + 600_000);
    expect(lockRemaining(key)).toBe(0);
    lock(key);
    expect(lockRemaining(key)).toBe(1_800_000);

    vi.setSystemTime(NOW + 30_000 + 120_000 + 600_000 + 1_800_000);
    expect(lockRemaining(key)).toBe(0);
    lock(key);
    expect(lockRemaining(key)).toBe(1_800_000);
  });

  it("resets failures and the lock level on success", () => {
    const key = "198.51.100.2";

    lock(key);
    vi.setSystemTime(NOW + 30_000);
    expect(lockRemaining(key)).toBe(0);

    resetFailures(key);

    for (let attempt = 0; attempt < 4; attempt += 1) {
      recordFailure(key);
    }

    expect(lockRemaining(key)).toBe(0);
    recordFailure(key);
    expect(lockRemaining(key)).toBe(30_000);
  });

  it("never locks an unknown source and grows then caps the delay", () => {
    const expected = [1000, 2000, 4000, 5000, 5000];

    expect(unknownDelayMs()).toBe(0);

    for (const delay of expected) {
      recordFailure("");
      expect(unknownDelayMs()).toBe(delay);
    }

    for (let attempt = 0; attempt < 10; attempt += 1) {
      recordFailure("");
      expect(lockRemaining("")).toBe(0);
    }

    expect(unknownDelayMs()).toBe(5000);

    resetUnknown();
    expect(unknownDelayMs()).toBe(0);
  });
});

describe("bucket bounds", () => {
  it("caps the map at 1024 records and expires old ones", () => {
    const marker = "192.0.2.1";

    lock(marker);
    expect(lockRemaining(marker)).toBe(30_000);

    for (let index = 0; index < 1024; index += 1) {
      recordFailure(`bucket-${index}`);
    }

    expect(lockRemaining(marker)).toBe(0);

    for (let attempt = 0; attempt < 4; attempt += 1) {
      recordFailure("bucket-0");
    }

    expect(lockRemaining("bucket-0")).toBe(30_000);

    vi.setSystemTime(NOW + 60 * 60 * 1000 + 1);
    expect(lockRemaining("bucket-0")).toBe(0);

    lock("bucket-0");
    expect(lockRemaining("bucket-0")).toBe(30_000);

    recordFailure("bucket-fresh");

    for (let attempt = 0; attempt < 4; attempt += 1) {
      recordFailure("bucket-fresh");
    }

    expect(lockRemaining("bucket-fresh")).toBe(30_000);
  });
});
