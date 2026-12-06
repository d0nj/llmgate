import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join, resolve } from "node:path";

const bundle = resolve(process.argv[2] ?? "dist/bundle");
const required = [
  "server.js",
  "platform.json",
  "drizzle/meta/_journal.json",
  ".next/static",
  "public",
];
const missing = required.filter((entry) => !existsSync(join(bundle, entry)));

if (missing.length > 0) {
  process.stderr.write(`Server bundle is missing:\n${missing.join("\n")}\n`);
  process.exit(1);
}

const stamp = JSON.parse(readFileSync(join(bundle, "platform.json"), "utf8"));

if (stamp.platform !== process.platform || stamp.arch !== process.arch) {
  process.stderr.write(
    `Server bundle targets ${stamp.platform}-${stamp.arch}, not ${process.platform}-${process.arch}.\n`,
  );
  process.exit(1);
}

if (stamp.platform !== "win32") {
  const serverDir = join(bundle, ".next", "server");
  const goRoutes = readdirSync(serverDir).filter((name) => name.startsWith("go-routes-"));

  if (goRoutes.length === 0) {
    process.stderr.write("Server bundle does not contain a compiled Go gateway.\n");
    process.exit(1);
  }

  if (goRoutes.some((name) => (statSync(join(serverDir, name)).mode & 0o111) === 0)) {
    process.stderr.write("Server bundle Go gateway is not executable.\n");
    process.exit(1);
  }
}

process.stdout.write(`Server bundle verified for ${stamp.platform}-${stamp.arch}\n`);
