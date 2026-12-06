import { cacheLife } from "next/cache";
import { parseReleaseTag } from "./release-tag";

const RELEASES_LATEST_URL = "https://api.github.com/repos/d0nj/llmgate/releases/latest";

async function fetchLatestReleaseVersion(): Promise<string> {
  "use cache";
  cacheLife({ stale: 300, revalidate: 900, expire: 86_400 });

  const response = await fetch(RELEASES_LATEST_URL, {
    headers: { accept: "application/vnd.github+json", "user-agent": "llmgate-dashboard" },
    signal: AbortSignal.timeout(3000),
  });

  if (!response.ok) {
    throw new Error(`github releases/latest responded ${response.status}`);
  }

  const version = parseReleaseTag(await response.json());

  if (version === null) {
    throw new Error("github releases/latest response missing tag_name");
  }

  return version;
}

export async function getLatestReleaseVersion(): Promise<string | null> {
  try {
    return await fetchLatestReleaseVersion();
  } catch {
    return null;
  }
}
