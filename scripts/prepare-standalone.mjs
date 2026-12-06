import { cpSync, existsSync, rmSync } from "node:fs";
import { resolve } from "node:path";

const standalone = resolve(".next/standalone");

if (!existsSync(standalone)) {
  process.stderr.write(
    ".next/standalone was not generated. Build with output: 'standalone' first.\n",
  );
  process.exit(1);
}

const assets = [
  ["public", resolve(standalone, "public")],
  [".next/static", resolve(standalone, ".next/static")],
];

for (const [source, destination] of assets) {
  if (!existsSync(source)) {
    continue;
  }

  rmSync(destination, { recursive: true, force: true });
  cpSync(source, destination, { recursive: true });
}

process.stdout.write("Standalone output prepared at .next/standalone\n");
