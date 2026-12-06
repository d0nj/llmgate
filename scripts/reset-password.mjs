import { randomBytes } from "node:crypto";
import { existsSync } from "node:fs";
import { resolve } from "node:path";
import Database from "better-sqlite3";
import { hashSync } from "bcryptjs";

const path = process.env.GATEWAY_DB ? resolve(process.env.GATEWAY_DB) : resolve("data", "llmgate.db");

if (!existsSync(path)) {
  process.stderr.write(`No database at ${path}. Start the server once first.\n`);
  process.exit(1);
}

const db = new Database(path);

const hasSettings = db
  .prepare("SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'settings'")
  .get();

if (!hasSettings) {
  process.stderr.write(`No settings table in ${path}. Start the server once first.\n`);
  db.close();
  process.exit(1);
}

const password = randomBytes(24).toString("base64url");
const passwordHash = hashSync(password, 10);
const sessionSecret = randomBytes(32).toString("hex");
const upsertSetting = db.prepare(
  "INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
);

db.transaction(() => {
  upsertSetting.run("password", passwordHash);
  upsertSetting.run("session_secret", sessionSecret);
})();

db.close();

process.stdout.write(`Dashboard password reset: ${password}\n`);
