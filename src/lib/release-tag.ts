export function parseReleaseTag(body: unknown): string | null {
  if (typeof body !== "object" || body === null || !("tag_name" in body)) {
    return null;
  }

  const tag = body.tag_name;

  if (typeof tag !== "string" || tag.length === 0) {
    return null;
  }

  return tag.replace(/^v/, "");
}
