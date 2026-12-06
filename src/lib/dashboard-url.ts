import "server-only";
import { headers } from "next/headers";

function firstHeader(value: string | null): string | undefined {
  return value?.split(",")[0]?.trim() || undefined;
}

export async function dashboardOrigin(): Promise<string> {
  const requestHeaders = await headers();
  const trustProxy = process.env.TRUST_PROXY === "true";
  const forwardedHost = trustProxy ? firstHeader(requestHeaders.get("x-forwarded-host")) : undefined;
  const forwardedProto = trustProxy ? firstHeader(requestHeaders.get("x-forwarded-proto")) : undefined;
  const host = forwardedHost ?? requestHeaders.get("host") ?? "localhost:20127";

  return `${forwardedProto ?? "http"}://${host}`;
}
