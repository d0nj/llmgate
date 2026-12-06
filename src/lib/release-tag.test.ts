import { describe, expect, it } from "vitest";
import { parseReleaseTag } from "@/src/lib/release-tag";

describe("parseReleaseTag", () => {
  it("strips the leading v from a tag name", () => {
    expect(parseReleaseTag({ tag_name: "v1.6.0" })).toBe("1.6.0");
  });

  it("keeps a tag name without a prefix", () => {
    expect(parseReleaseTag({ tag_name: "1.6.0" })).toBe("1.6.0");
  });

  it("rejects bodies without a tag name", () => {
    expect(parseReleaseTag({ message: "Not Found" })).toBeNull();
    expect(parseReleaseTag(null)).toBeNull();
    expect(parseReleaseTag("v1.6.0")).toBeNull();
  });

  it("rejects empty or non-string tag names", () => {
    expect(parseReleaseTag({ tag_name: "" })).toBeNull();
    expect(parseReleaseTag({ tag_name: 7 })).toBeNull();
  });
});
