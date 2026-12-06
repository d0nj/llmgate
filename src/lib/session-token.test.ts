import { describe, expect, it } from "vitest";
import { createSessionToken, verifySessionToken } from "./session-token";

const SECRET = "test-password";
const NOW = 1_800_000_000_000;

describe("session tokens", () => {
  it("signs tokens with SHA-512", () => {
    const token = createSessionToken(NOW + 60_000, SECRET);
    const [version, expires, signature] = token.split(".");

    expect(version).toBe("v1");
    expect(expires).toBe(String(NOW + 60_000));
    expect(signature).toHaveLength(128);
    expect(verifySessionToken(token, SECRET, NOW)).toBe(true);
  });

  it("rejects tampering, wrong secrets and expiry", () => {
    const token = createSessionToken(NOW + 60_000, SECRET);
    const [version, expires, signature] = token.split(".");

    expect(verifySessionToken(`${version}.${Number(expires) + 1}.${signature}`, SECRET, NOW)).toBe(false);
    expect(verifySessionToken(token, "other-secret", NOW)).toBe(false);
    expect(verifySessionToken(token, SECRET, NOW + 60_000)).toBe(false);
    expect(verifySessionToken(`${version}.${expires}`, SECRET, NOW)).toBe(false);
  });
});
