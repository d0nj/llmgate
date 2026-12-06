import Database from "better-sqlite3";
import { drizzle } from "drizzle-orm/better-sqlite3";
import { mkdirSync } from "node:fs";
import { dirname } from "node:path";
import { usageDayKey } from "@/src/lib/usage-time";
import { databasePath } from "./path";
import {
  aliases,
  clientKeys,
  comboModels,
  combos,
  providerConfigs,
  providerKeys,
  providers,
  requestAttempts,
  settings,
  usageEvents,
} from "./schema";

export function createDb(path: string) {
  if (path !== ":memory:") {
    mkdirSync(dirname(path), { recursive: true });
  }

  const sqlite = new Database(path);
  sqlite.pragma("journal_mode = WAL");
  sqlite.pragma("busy_timeout = 5000");
  sqlite.pragma("foreign_keys = ON");
  sqlite.function("usage_day", { deterministic: true }, (value) => usageDayKey(Number(value)));

  return drizzle(sqlite, {
    schema: {
      aliases,
      clientKeys,
      comboModels,
      combos,
      providerConfigs,
      providerKeys,
      providers,
      requestAttempts,
      settings,
      usageEvents,
    },
  });
}

export type Db = ReturnType<typeof createDb>;

// SAFETY: globalThis is the single shared global object for this process, and llmgateDb is only ever assigned a Db by getDb.
const globalForDb = globalThis as typeof globalThis & { llmgateDb?: Db };

export function getDb(): Db {
  if (!globalForDb.llmgateDb) {
    globalForDb.llmgateDb = createDb(databasePath);
  }

  return globalForDb.llmgateDb;
}
