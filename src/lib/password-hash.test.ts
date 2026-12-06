import { describe, expect, it } from "vitest";
import { createPassword, hashPassword, verifyPasswordHash } from "./password-hash";

describe("dashboard passwords", () => {
  it("hashes without keeping the plaintext", async () => {
    const password = "correct horse battery staple";
    const passwordHash = await hashPassword(password);

    expect(passwordHash).not.toContain(password);
    expect(passwordHash.startsWith("$2")).toBe(true);
    expect(await verifyPasswordHash(password, passwordHash)).toBe(true);
    expect(await verifyPasswordHash("wrong password", passwordHash)).toBe(false);
  });

  it("generates a unique password each time", () => {
    const first = createPassword();
    const second = createPassword();

    expect(first).toHaveLength(32);
    expect(first).not.toBe(second);
  });
});
