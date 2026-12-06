import { createHmac, timingSafeEqual } from "node:crypto";

const VERSION = "v1";

function sign(value: string, secret: string): string {
  return createHmac("sha512", secret).update(value).digest("hex");
}

function sameSecret(left: string, right: string): boolean {
  const a = Buffer.from(left);
  const b = Buffer.from(right);

  return a.length === b.length && timingSafeEqual(a, b);
}

export function createSessionToken(expires: number, secret: string): string {
  const value = `${VERSION}.${expires}`;

  return `${value}.${sign(value, secret)}`;
}

export function verifySessionToken(token: string, secret: string, now = Date.now()): boolean {
  const parts = token.split(".");

  if (parts.length !== 3 || parts[0] !== VERSION) {return false;}
  const expires = Number(parts[1]);

  if (!Number.isFinite(expires) || expires <= now) {return false;}

  return sameSecret(parts[2], sign(`${VERSION}.${parts[1]}`, secret));
}
