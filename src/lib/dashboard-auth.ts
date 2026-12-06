import "server-only";
import { randomBytes } from "node:crypto";
import { eq } from "drizzle-orm";
import type { Db } from "@/src/db";
import { getDb } from "@/src/db";
import { settings } from "@/src/db/schema";
import { createPassword, hashPassword, verifyPasswordHash } from "./password-hash";

const PASSWORD_SETTING = "password";
const SESSION_SECRET_SETTING = "session_secret";

type SettingsWriter = Pick<Db, "insert">;

function readSetting(key: string): string | null {
  const row = getDb().select().from(settings).where(eq(settings.key, key)).all()[0];

  return row?.value ?? null;
}

function writeSetting(db: SettingsWriter, key: string, value: string): void {
  db.insert(settings)
    .values({ key, value })
    .onConflictDoUpdate({ target: settings.key, set: { value } })
    .run();
}

export async function ensureDashboardPassword(): Promise<string | null> {
  if (readSetting(PASSWORD_SETTING)) {return null;}

  const password = createPassword();
  const passwordHash = await hashPassword(password);

  const result = getDb()
    .insert(settings)
    .values({ key: PASSWORD_SETTING, value: passwordHash })
    .onConflictDoNothing()
    .run();

  if (result.changes === 0) {return null;}

  process.stdout.write(`llmgate: generated dashboard password: ${password}\n`);

  return password;
}

export async function hasDashboardPassword(): Promise<boolean> {
  return readSetting(PASSWORD_SETTING) !== null;
}

export async function verifyDashboardPassword(candidate: string): Promise<boolean> {
  const passwordHash = readSetting(PASSWORD_SETTING);

  if (!passwordHash) {return false;}

  return verifyPasswordHash(candidate, passwordHash);
}

export function getSessionSecret(): string {
  const existing = readSetting(SESSION_SECRET_SETTING);

  if (existing) {return existing;}

  const generated = randomBytes(32).toString("hex");
  getDb()
    .insert(settings)
    .values({ key: SESSION_SECRET_SETTING, value: generated })
    .onConflictDoNothing()
    .run();

  return readSetting(SESSION_SECRET_SETTING) ?? generated;
}

export function rotateSessionSecret(): void {
  writeSetting(getDb(), SESSION_SECRET_SETTING, randomBytes(32).toString("hex"));
}

export type PasswordChange = { ok: true } | { ok: false; error: string };

export async function changeDashboardPassword(
  currentPassword: string,
  newPassword: string,
): Promise<PasswordChange> {
  if (!newPassword) {
    return { ok: false, error: "New password is required" };
  }

  if (Buffer.byteLength(newPassword, "utf8") > 72) {
    return { ok: false, error: "Password must be 72 bytes or fewer" };
  }

  const passwordHash = readSetting(PASSWORD_SETTING);

  if (passwordHash) {
    if (!currentPassword) {
      return { ok: false, error: "Current password is required" };
    }

    if (!(await verifyPasswordHash(currentPassword, passwordHash))) {
      return { ok: false, error: "Current password is incorrect" };
    }
  }

  const newPasswordHash = await hashPassword(newPassword);
  const sessionSecret = randomBytes(32).toString("hex");

  getDb().transaction((tx) => {
    writeSetting(tx, PASSWORD_SETTING, newPasswordHash);
    writeSetting(tx, SESSION_SECRET_SETTING, sessionSecret);
  });

  return { ok: true };
}
