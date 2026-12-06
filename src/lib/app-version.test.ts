import { describe, expect, it } from "vitest";
import { isVersionBehind } from "@/src/lib/app-version";

describe("isVersionBehind", () => {
  it("reports a newer latest release as behind", () => {
    expect(isVersionBehind("1.6.0", "1.6.1")).toBe(true);
    expect(isVersionBehind("1.6.0", "1.7.0")).toBe(true);
    expect(isVersionBehind("1.6", "1.6.1")).toBe(true);
    expect(isVersionBehind("1.9.0", "2.0.0")).toBe(true);
  });

  it("reports matching or newer running versions as current", () => {
    expect(isVersionBehind("1.6.0", "1.6.0")).toBe(false);
    expect(isVersionBehind("1.7.0", "1.6.9")).toBe(false);
  });

  it("never claims an upgrade for unparseable versions", () => {
    expect(isVersionBehind("dev", "1.6.1")).toBe(false);
    expect(isVersionBehind("1.6.0", "unknown")).toBe(false);
    expect(isVersionBehind("", "1.6.1")).toBe(false);
  });
});
