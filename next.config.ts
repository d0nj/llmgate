import { readFileSync } from "node:fs";
import type { NextConfig } from "next";

function readAppVersion(): string {
  const pkg: unknown = JSON.parse(readFileSync("packages/cli/package.json", "utf8"));

  if (typeof pkg === "object" && pkg !== null && "version" in pkg && typeof pkg.version === "string") {
    return pkg.version;
  }

  return "dev";
}

const nextConfig: NextConfig = {
  output: "standalone",
  cacheComponents: true,
  partialPrefetching: true,
  compress: false,
  images: {
    unoptimized: true,
  },
  serverExternalPackages: ["better-sqlite3"],
  env: {
    NEXT_PUBLIC_APP_VERSION: readAppVersion(),
  },
  experimental: {
    goRoutes: true,
  },
};

export default nextConfig;
