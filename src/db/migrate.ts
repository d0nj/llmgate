import { migrate } from "drizzle-orm/better-sqlite3/migrator";
import { resolve } from "node:path";
import { getDb } from "./index";

export function runMigrations() {
  migrate(getDb(), { migrationsFolder: resolve("drizzle") });
}
