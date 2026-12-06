import { existsSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";

const standalone = resolve(".next/standalone");
const required = [
  join(standalone, "server.js"),
  join(standalone, "public"),
  join(standalone, ".next", "static"),
];
const missing = required.filter((entry) => !existsSync(entry));

if (missing.length > 0) {
  process.stderr.write(`Standalone output is missing:\n${missing.join("\n")}\n`);
  process.exit(1);
}

const serverDir = join(standalone, ".next", "server");
const hasGoRoutes =
  existsSync(serverDir) && readdirSync(serverDir).some((name) => name.startsWith("go-routes-"));

if (!hasGoRoutes) {
  process.stderr.write("Standalone output does not contain compiled Go routes.\n");
  process.exit(1);
}

process.stdout.write("Standalone output verified\n");
