import { resolve } from "node:path";
import { eq } from "drizzle-orm";
import { migrate } from "drizzle-orm/better-sqlite3/migrator";
import { beforeEach, describe, expect, it } from "vitest";
import { createDb } from "@/src/db";
import type { Db } from "@/src/db";
import { settings } from "@/src/db/schema";
import {
  ensureDashboardPassword,
  getSessionSecret,
  verifyDashboardPassword,
} from "./dashboard-auth";

const globalForDb = globalThis as typeof globalThis & { llmgateDb?: Db };

function setup(): Db {
  const db = createDb(":memory:");
  migrate(db, { migrationsFolder: resolve("drizzle") });

  return db;
}

function storedPassword(db: Db): string | undefined {
  return db.select().from(settings).where(eq(settings.key, "password")).all()[0]?.value;
}

describe("ensureDashboardPassword", () => {
  beforeEach(() => {
    globalForDb.llmgateDb = setup();
  });

  it("generates a password once and reuses it on later starts", async () => {
    const db = globalForDb.llmgateDb;

    if (!db) {throw new Error("missing test database");}

    const password = await ensureDashboardPassword();

    expect(password).toBeTruthy();

    const hash = storedPassword(db);

    expect(hash).toBeTruthy();
    expect(await ensureDashboardPassword()).toBeNull();
    expect(storedPassword(db)).toBe(hash);
    expect(await verifyDashboardPassword(password ?? "")).toBe(true);
  });

  it("leaves an existing password hash untouched", async () => {
    const db = globalForDb.llmgateDb;

    if (!db) {throw new Error("missing test database");}

    db.insert(settings).values({ key: "password", value: "existing-hash" }).run();

    expect(await ensureDashboardPassword()).toBeNull();
    expect(storedPassword(db)).toBe("existing-hash");
  });

  it("keeps the session secret stable", () => {
    const secret = getSessionSecret();

    expect(secret).toMatch(/^[0-9a-f]{64}$/);
    expect(getSessionSecret()).toBe(secret);
  });
});
