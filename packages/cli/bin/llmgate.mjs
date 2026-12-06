#!/usr/bin/env node

import { spawn } from "node:child_process";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { parseArgs } from "node:util";
import { x as extract } from "tar";

const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
const repository = "d0nj/llmgate";
const supported = new Set(["linux-x64", "win32-x64"]);
const bundleBase = (
  process.env.LLMGATE_BUNDLE_BASE || `https://github.com/${repository}/releases/download`
).replace(/\/+$/, "");

const help = `llmgate ${pkg.version}

Usage:
  llmgate [options]

Runs the llm:gate server and dashboard. The first run downloads the server bundle
for this platform from the GitHub release.

Options:
  -p, --port <port>     Port to listen on (default: PORT or 20127)
  -H, --host <host>     Host to bind (default: 127.0.0.1)
      --db <path>       SQLite database path (default: --data-dir/llmgate.db)
      --data-dir <dir>  Data directory (default: ~/.llmgate)
      --no-open         Do not open the dashboard in a browser
  -h, --help            Show this help
  -v, --version         Show the CLI version

Environment:
  GATEWAY_DB             Overrides --data-dir/llmgate.db
  GATEWAY_INTERNAL_URL   Overrides http://127.0.0.1:<port>
  TRUST_PROXY            Set true behind a trusted reverse proxy
  LLMGATE_DATA_DIR       Overrides ~/.llmgate
  LLMGATE_BUNDLE_BASE    Overrides the bundle download base URL

Examples:
  llmgate
  llmgate --port 8080 --host 0.0.0.0
  llmgate --db ./data/llmgate.db`;

function fail(message) {
  process.stderr.write(`llmgate: ${message}\n`);
  process.exitCode = 1;
}

function displayHost(host) {
  if (host === "0.0.0.0" || host === "::") {
    return "localhost";
  }

  return host.includes(":") ? `[${host}]` : host;
}

function hasGlibc() {
  if (process.platform !== "linux") {
    return true;
  }

  const report = process.report?.getReport?.();
  return Boolean(report?.header?.glibcVersionRuntime);
}

function openBrowser(url) {
  const command =
    process.platform === "darwin" ? "open" : process.platform === "win32" ? "cmd" : "xdg-open";
  const args = process.platform === "win32" ? ["/c", "start", "", url] : [url];
  const opener = spawn(command, args, { detached: true, stdio: "ignore" });

  opener.on("error", () => {});
  opener.unref();
}

async function openWhenReady(url, healthUrl) {
  for (let attempt = 0; attempt < 40; attempt += 1) {
    const response = await fetch(healthUrl).catch(() => null);

    if (response?.ok) {
      openBrowser(url);
      return;
    }

    await new Promise((resolveDelay) => {
      setTimeout(resolveDelay, 250);
    });
  }
}

function makeGatewayExecutable(dir) {
  if (process.platform === "win32") {
    return;
  }

  const serverDir = join(dir, ".next", "server");

  if (!existsSync(serverDir)) {
    return;
  }

  for (const name of readdirSync(serverDir)) {
    if (name.startsWith("go-routes-")) {
      chmodSync(join(serverDir, name), 0o755);
    }
  }
}

async function ensureRuntime(dataDir, platformKey) {
  const runtimeDir = join(dataDir, "runtime", pkg.version, platformKey);
  const serverPath = join(runtimeDir, "server.js");
  const migrationsPath = join(runtimeDir, "drizzle", "meta", "_journal.json");

  if (existsSync(serverPath) && existsSync(migrationsPath)) {
    makeGatewayExecutable(runtimeDir);
    return runtimeDir;
  }

  const asset = `llmgate-${pkg.version}-${platformKey}.tar.gz`;
  const url = `${bundleBase}/v${pkg.version}/${asset}`;
  const archive = join(dataDir, "runtime", `download-${process.pid}.tar.gz`);
  const staging = `${runtimeDir}.tmp-${process.pid}`;

  process.stdout.write(`Downloading ${platformKey} server bundle...\n`);

  const response = await fetch(url);

  if (!response.ok) {
    throw new Error(`download failed with ${response.status}: ${url}`);
  }

  mkdirSync(dirname(archive), { recursive: true });
  writeFileSync(archive, Buffer.from(await response.arrayBuffer()));
  rmSync(staging, { recursive: true, force: true });
  mkdirSync(staging, { recursive: true });

  try {
    await extract({ file: archive, cwd: staging });
  } catch (error) {
    rmSync(staging, { recursive: true, force: true });
    throw error;
  } finally {
    rmSync(archive, { force: true });
  }

  const stampPath = join(staging, "platform.json");

  if (!existsSync(join(staging, "server.js")) || !existsSync(stampPath)) {
    rmSync(staging, { recursive: true, force: true });
    throw new Error("the downloaded bundle is incomplete");
  }

  const stamp = JSON.parse(readFileSync(stampPath, "utf8"));

  if (stamp.platform !== process.platform || stamp.arch !== process.arch) {
    rmSync(staging, { recursive: true, force: true });
    throw new Error(
      `the downloaded bundle targets ${stamp.platform}-${stamp.arch}, not ${process.platform}-${process.arch}`,
    );
  }

  makeGatewayExecutable(staging);

  rmSync(runtimeDir, { recursive: true, force: true });
  renameSync(staging, runtimeDir);

  return runtimeDir;
}

async function main() {
  let parsed;

  try {
    parsed = parseArgs({
      options: {
        port: { type: "string", short: "p" },
        host: { type: "string", short: "H" },
        db: { type: "string" },
        "data-dir": { type: "string" },
        "no-open": { type: "boolean" },
        help: { type: "boolean", short: "h" },
        version: { type: "boolean", short: "v" },
      },
    });
  } catch (error) {
    fail(error.message);
    return;
  }

  const { values } = parsed;

  if (values.help) {
    process.stdout.write(`${help}\n`);
    return;
  }

  if (values.version) {
    process.stdout.write(`llmgate ${pkg.version}\n`);
    return;
  }

  const port = Number(values.port || process.env.PORT || 20_127);

  if (!Number.isInteger(port) || port < 1 || port > 65_535) {
    fail("--port must be an integer between 1 and 65535");
    return;
  }

  const host = values.host || "127.0.0.1";
  const dataDir = resolve(values["data-dir"] || process.env.LLMGATE_DATA_DIR || join(homedir(), ".llmgate"));
  const dbPath = resolve(values.db || process.env.GATEWAY_DB || join(dataDir, "llmgate.db"));
  const platformKey = `${process.platform}-${process.arch}`;

  if (!supported.has(platformKey)) {
    fail(
      `no prebuilt server bundle for ${platformKey}.\n` +
        `Supported platforms: ${[...supported].join(", ")}.\n` +
        "Build llm:gate from source for this platform.",
    );
    return;
  }

  if (!hasGlibc()) {
    fail(
      "the Linux server bundle requires glibc.\n" +
        "Use the Docker image or build llm:gate from source on musl systems.",
    );
    return;
  }

  mkdirSync(dirname(dbPath), { recursive: true });

  let appDir;

  try {
    appDir = await ensureRuntime(dataDir, platformKey);
  } catch (error) {
    fail(error.message);
    return;
  }

  const internalHost = host === "0.0.0.0" || host === "::" ? "127.0.0.1" : host;
  const internalAuthority = internalHost.includes(":") ? `[${internalHost}]` : internalHost;
  const dashboardUrl = `http://${displayHost(host)}:${port}`;

  process.stdout.write(
    [`llmgate ${pkg.version}`, `Dashboard: ${dashboardUrl}`, `Database: ${dbPath}`, ""].join(
      "\n",
    ),
  );

  const child = spawn(process.execPath, [join(appDir, "server.js")], {
    cwd: appDir,
    stdio: "inherit",
    env: {
      ...process.env,
      NODE_ENV: "production",
      NEXT_TELEMETRY_DISABLED: "1",
      PORT: String(port),
      HOSTNAME: host,
      GATEWAY_DB: dbPath,
      GATEWAY_INTERNAL_URL:
        process.env.GATEWAY_INTERNAL_URL || `http://${internalAuthority}:${port}`,
    },
  });

  child.on("error", (error) => {
    fail(error.message);
  });

  child.on("exit", (code, signal) => {
    process.exitCode = code ?? (signal ? 1 : 0);
  });

  for (const signal of ["SIGINT", "SIGTERM"]) {
    process.on(signal, () => {
      child.kill(signal);
    });
  }

  if (!values["no-open"]) {
    void openWhenReady(dashboardUrl, `http://${internalAuthority}:${port}/health`);
  }
}

await main();
