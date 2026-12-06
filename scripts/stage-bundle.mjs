import {
  chmodSync,
  cpSync,
  existsSync,
  mkdirSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { join, resolve } from "node:path";

const standalone = resolve(".next/standalone");
const drizzle = resolve("drizzle");
const target = resolve("dist/bundle");
const platform = process.argv[2] ?? process.platform;
const arch = process.argv[3] ?? process.arch;

if (!existsSync(join(standalone, "server.js"))) {
  process.stderr.write(
    ".next/standalone/server.js was not found. Build the app before staging a bundle.\n",
  );
  process.exit(1);
}

if (!existsSync(join(drizzle, "meta", "_journal.json"))) {
  process.stderr.write("drizzle/meta/_journal.json was not found.\n");
  process.exit(1);
}

rmSync(target, { recursive: true, force: true });
mkdirSync(target, { recursive: true });
cpSync(standalone, target, { recursive: true, dereference: true });
cpSync(drizzle, join(target, "drizzle"), { recursive: true });

if (platform !== "win32") {
  const serverDir = join(target, ".next", "server");

  for (const name of readdirSync(serverDir)) {
    if (name.startsWith("go-routes-")) {
      chmodSync(join(serverDir, name), 0o755);
    }
  }
}

writeFileSync(join(target, "platform.json"), `${JSON.stringify({ platform, arch })}\n`);

process.stdout.write(`Bundle staged at dist/bundle (${platform}-${arch})\n`);
