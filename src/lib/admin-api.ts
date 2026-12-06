import "server-only";
import { cookies } from "next/headers";
import { z } from "zod";
import { SESSION_COOKIE_NAME } from "./session";

const INTERNAL_URL = process.env.GATEWAY_INTERNAL_URL ?? "http://127.0.0.1:20127";

export type JsonObject = { [key: string]: JsonValue | undefined };

export type JsonValue = string | number | boolean | null | Array<JsonValue> | JsonObject;

export type AdminResult = {
  ok: boolean;
  status: number;
  data: JsonObject | null;
  error: string;
};

const responseSchema = z.record(z.string(), z.json());

const errorSchema = z.union([
  z.string(),
  z.object({ message: z.string() }).transform((value) => value.message),
]);

function parseAdminResponse(text: string): JsonObject | null {
  try {
    const parsed = z.json().safeParse(JSON.parse(text));

    if (!parsed.success) {return null;}

    const response = responseSchema.safeParse(parsed.data);

    return response.success ? response.data : null;
  } catch {
    return null;
  }
}

function adminError(data: JsonObject | null, text: string, status: number): string {
  const parsed = errorSchema.safeParse(data?.error);

  return parsed.success ? parsed.data : text || `Request failed with ${status}`;
}

export async function adminRequest(payload: JsonObject): Promise<AdminResult> {
  const token = (await cookies()).get(SESSION_COOKIE_NAME)?.value;
  const requestHeaders = new Headers({ "content-type": "application/json" });

  if (token) {
    requestHeaders.set("cookie", `${SESSION_COOKIE_NAME}=${token}`);
  }

  const response = await fetch(`${INTERNAL_URL}/admin`, {
    method: "POST",
    headers: requestHeaders,
    body: JSON.stringify(payload),
    cache: "no-store",
  });

  const text = await response.text();
  const data = parseAdminResponse(text);

  return {
    ok: response.ok,
    status: response.status,
    data,
    error: adminError(data, text, response.status),
  };
}
