import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  cacheComponents: true,
  partialPrefetching: true,
  compress: false,
  images: {
    unoptimized: true,
  },
  serverExternalPackages: ["better-sqlite3"],
  experimental: {
    goRoutes: true,
  },
};

export default nextConfig;
