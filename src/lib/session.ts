import "server-only";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { getSessionSecret } from "./dashboard-auth";
import { dashboardOrigin } from "./dashboard-url";
import { createSessionToken, verifySessionToken } from "./session-token";

export const SESSION_COOKIE_NAME = "llmgate_session";
const SESSION_TTL_MS = 24 * 60 * 60 * 1000;

export async function createSession(): Promise<void> {
  const expires = Date.now() + SESSION_TTL_MS;
  const token = createSessionToken(expires, getSessionSecret());
  const secure = (await dashboardOrigin()).startsWith("https://");
  (await cookies()).set(SESSION_COOKIE_NAME, token, {
    httpOnly: true,
    sameSite: "lax",
    secure,
    path: "/",
    expires: new Date(expires),
  });
}

export async function hasSession(): Promise<boolean> {
  const token = (await cookies()).get(SESSION_COOKIE_NAME)?.value;

  if (!token) {return false;}

  return verifySessionToken(token, getSessionSecret());
}

export async function requireSession(): Promise<void> {
  if (!(await hasSession())) {redirect("/login");}
}

export async function destroySession(): Promise<void> {
  (await cookies()).delete(SESSION_COOKIE_NAME);
}
