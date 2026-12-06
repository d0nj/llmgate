import { randomBytes } from "node:crypto";
import { compare, hash } from "bcryptjs";

const BCRYPT_ROUNDS = 10;
const PASSWORD_BYTES = 24;

export function createPassword(): string {
  return randomBytes(PASSWORD_BYTES).toString("base64url");
}

export async function hashPassword(password: string): Promise<string> {
  return hash(password, BCRYPT_ROUNDS);
}

export async function verifyPasswordHash(password: string, passwordHash: string): Promise<boolean> {
  try {
    return await compare(password, passwordHash);
  } catch {
    return false;
  }
}
