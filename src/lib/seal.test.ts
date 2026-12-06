import { mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  deriveSessionSecret,
  fingerprint,
  keyCheck,
  loadMasterKey,
  masterKeyPath,
  open,
  seal,
  sealWithNonce,
} from "./seal";

const PREFIX = "sealed:v1:";
const FIXTURE_KEY = Buffer.from("0123456789abcdef0123456789abcdef", "utf8");
const FIXTURE_NONCE = Buffer.from("nonce-123456", "utf8");
const FIXTURE_PLAINTEXT = "sk-test-provider-key-0123456789";
const FIXTURE_AAD = "llmgate/provider-key/v1:openai:42";

const FIXTURE_SEALED =
  "sealed:v1:bm9uY2UtMTIzNDU2RxeU6ZVgp-K-RNk61owWCmzlzbGiLA-9hdJBiptWKQLX6gOeijHp2bD11hYkTYA";

const FIXTURE_KEY_CHECK = "e96b9502a71c403f4b0ac42824acce8471341b7cc6e4cbdd3cb16eeb631933ac";
const FIXTURE_FINGERPRINT = "6c57166e4801e9fdbe4d44c59b16ff388afe5136095d7f51d6a88a48007b3a1a";
const FIXTURE_SESSION_SECRET = "a6bf740c42873f47aba58bd73749bd342f75f8db2f20bbd9a1c0ccbf27d28978";

const OTHER_PLAINTEXT = "sk-ant-test-9876543210";
const OTHER_AAD = "llmgate/provider-key/v1:anthropic:7";
const OTHER_SEALED = "sealed:v1:YWJjZGVmZ2hpamtsGqfk3qWRQKcGb4Y8M6FvCWkFiC2IsGZRAO2bji5SIyoVDPPJvd8";

let tempDir: string;

beforeEach(() => {
  tempDir = mkdtempSync(join(tmpdir(), "llmgate-seal-"));
  vi.stubEnv("GATEWAY_MASTER_KEY", "");
  vi.stubEnv("GATEWAY_MASTER_KEY_FILE", "");
  vi.stubEnv("APPDATA", tempDir);
  vi.stubEnv("HOME", tempDir);
  vi.stubEnv("XDG_CONFIG_HOME", tempDir);
});

afterEach(() => {
  vi.unstubAllEnvs();
  rmSync(tempDir, { recursive: true, force: true });
});

function mutate(sealed: string, index: number): string {
  const raw = Buffer.from(sealed.slice(PREFIX.length), "base64url");
  raw[index] ^= 0x01;

  return PREFIX + raw.toString("base64url");
}

function expectedConfigPath(): string {
  if (process.platform === "win32") {
    return join(tempDir, "llmgate", "master.key");
  }

  if (process.platform === "darwin") {
    return join(tempDir, "Library", "Application Support", "llmgate", "master.key");
  }

  return join(tempDir, "llmgate", "master.key");
}

describe("seal", () => {
  it("round trips plaintext and uses a fresh nonce", () => {
    const sealed = seal(FIXTURE_KEY, "provider secret", FIXTURE_AAD);
    expect(sealed.startsWith(PREFIX)).toBe(true);
    expect(open(FIXTURE_KEY, sealed, FIXTURE_AAD).toString("utf8")).toBe("provider secret");

    const again = seal(FIXTURE_KEY, "provider secret", FIXTURE_AAD);
    expect(again).not.toBe(sealed);

    const empty = seal(FIXTURE_KEY, Buffer.alloc(0), FIXTURE_AAD);
    expect(open(FIXTURE_KEY, empty, FIXTURE_AAD)).toEqual(Buffer.alloc(0));
  });

  it("matches the shared fixture and opens the Go fixture", () => {
    const sealed = sealWithNonce(FIXTURE_KEY, FIXTURE_NONCE, FIXTURE_PLAINTEXT, FIXTURE_AAD);
    expect(sealed).toBe(FIXTURE_SEALED);
    expect(open(FIXTURE_KEY, FIXTURE_SEALED, FIXTURE_AAD).toString("utf8")).toBe(FIXTURE_PLAINTEXT);
    expect(open(FIXTURE_KEY, OTHER_SEALED, OTHER_AAD).toString("utf8")).toBe(OTHER_PLAINTEXT);

    expect(keyCheck(FIXTURE_KEY)).toBe(FIXTURE_KEY_CHECK);
    expect(fingerprint(FIXTURE_KEY, "openai", FIXTURE_PLAINTEXT)).toBe(FIXTURE_FINGERPRINT);
    expect(deriveSessionSecret(FIXTURE_KEY)).toBe(FIXTURE_SESSION_SECRET);
  });

  it("rejects tampering, wrong keys, wrong AAD and malformed values", () => {
    const wrongKey = Buffer.alloc(32, 0x42);
    const raw = Buffer.from(FIXTURE_SEALED.slice(PREFIX.length), "base64url");

    const malformed = [
      "",
      PREFIX,
      "sealed:v2:" + FIXTURE_SEALED.slice(PREFIX.length),
      PREFIX + "!!!!",
      PREFIX + Buffer.alloc(27).toString("base64url"),
      PREFIX + Buffer.alloc(57, 1).toString("base64"),
      " " + FIXTURE_SEALED,
    ];

    expect(() => open(wrongKey, FIXTURE_SEALED, FIXTURE_AAD)).toThrow();
    expect(() => open(FIXTURE_KEY, FIXTURE_SEALED, FIXTURE_AAD + "x")).toThrow();
    expect(() => open(FIXTURE_KEY, mutate(FIXTURE_SEALED, 0), FIXTURE_AAD)).toThrow();
    expect(() => open(FIXTURE_KEY, mutate(FIXTURE_SEALED, 12), FIXTURE_AAD)).toThrow();
    expect(() => open(FIXTURE_KEY, mutate(FIXTURE_SEALED, raw.length - 1), FIXTURE_AAD)).toThrow();

    for (const sealed of malformed) {
      expect(() => open(FIXTURE_KEY, sealed, FIXTURE_AAD)).toThrow("seal: sealed value cannot be opened");
    }
  });

  it("validates key and nonce lengths", () => {
    expect(() => seal(Buffer.alloc(31), "secret", FIXTURE_AAD)).toThrow(/master key/);
    expect(() => seal(Buffer.alloc(33), "secret", FIXTURE_AAD)).toThrow(/master key/);
    expect(() => sealWithNonce(FIXTURE_KEY, Buffer.alloc(11), "secret", FIXTURE_AAD)).toThrow(/nonce/);
    expect(() => sealWithNonce(FIXTURE_KEY, Buffer.alloc(13), "secret", FIXTURE_AAD)).toThrow(/nonce/);
    expect(() => open(Buffer.alloc(31), FIXTURE_SEALED, FIXTURE_AAD)).toThrow(/master key/);
  });

  it("derives deterministic provider-scoped fingerprints", () => {
    const first = fingerprint(FIXTURE_KEY, "openai", "sk-one");
    const second = fingerprint(FIXTURE_KEY, "openai", "sk-one");
    expect(first).toBe(second);
    expect(first).toMatch(/^[0-9a-f]{64}$/);
    expect(fingerprint(FIXTURE_KEY, "openai", "sk-two")).not.toBe(first);
    expect(fingerprint(FIXTURE_KEY, "anthropic", "sk-one")).not.toBe(first);
    expect(fingerprint(Buffer.alloc(32, 1), "openai", "sk-one")).not.toBe(first);
  });

  it("derives a stable session secret", () => {
    expect(deriveSessionSecret(FIXTURE_KEY)).toMatch(/^[0-9a-f]{64}$/);
    expect(deriveSessionSecret(FIXTURE_KEY)).toBe(deriveSessionSecret(FIXTURE_KEY));
    expect(deriveSessionSecret(Buffer.alloc(32, 1))).not.toBe(FIXTURE_SESSION_SECRET);
  });
});

describe("master key", () => {
  it("loads hex and base64url environment keys", () => {
    const key = Buffer.alloc(32, 0xab);
    vi.stubEnv("GATEWAY_MASTER_KEY", key.toString("hex"));
    expect(loadMasterKey()).toEqual(key);

    vi.stubEnv("GATEWAY_MASTER_KEY", key.toString("base64url"));
    expect(loadMasterKey()).toEqual(key);

    vi.stubEnv("GATEWAY_MASTER_KEY", key.toString("base64"));
    expect(loadMasterKey()).toEqual(key);
  });

  it("loads a configured key file and lets the env key win", () => {
    const fileKey = Buffer.alloc(32, 0x11);
    const envKey = Buffer.alloc(32, 0x22);
    const path = join(tempDir, "master.key");
    writeFileSync(path, fileKey.toString("base64url") + "\n", { mode: 0o600 });

    vi.stubEnv("GATEWAY_MASTER_KEY_FILE", path);
    expect(loadMasterKey()).toEqual(fileKey);

    vi.stubEnv("GATEWAY_MASTER_KEY", envKey.toString("hex"));
    expect(loadMasterKey()).toEqual(envKey);
  });

  it("rejects invalid environment keys", () => {
    const values = [
      "abcd",
      "0".repeat(62),
      "0".repeat(66),
      "not base64!",
      Buffer.alloc(31).toString("base64url"),
      Buffer.alloc(32).toString("base64url") + "==",
    ];

    for (const value of values) {
      vi.stubEnv("GATEWAY_MASTER_KEY", value);
      expect(() => loadMasterKey()).toThrow(/GATEWAY_MASTER_KEY/);
    }
  });

  it("rejects an invalid key file", () => {
    const path = join(tempDir, "master.key");
    writeFileSync(path, "abcd", { mode: 0o600 });
    vi.stubEnv("GATEWAY_MASTER_KEY_FILE", path);
    expect(() => loadMasterKey()).toThrow(path);
  });

  it("rejects a missing configured file without generating one", () => {
    const path = join(tempDir, "missing.key");
    vi.stubEnv("GATEWAY_MASTER_KEY_FILE", path);
    expect(() => loadMasterKey()).toThrow(path);
    expect(() => statSync(path)).toThrow();
  });

  it("generates a key file once in the temp config directory", () => {
    const path = masterKeyPath();
    expect(path).toBe(expectedConfigPath());

    const key = loadMasterKey();
    expect(key).toHaveLength(32);

    const contents = readFileSync(path, "utf8");
    expect(contents).toBe(key.toString("base64url"));
    expect(contents.endsWith("\n")).toBe(false);
    expect(loadMasterKey()).toEqual(key);
  });

  it.skipIf(process.platform === "win32")("restricts the generated key file permissions", () => {
    const path = masterKeyPath();
    loadMasterKey();
    const fileMode = statSync(path).mode & 0o777;
    const directoryMode = statSync(dirname(path)).mode & 0o777;

    expect(fileMode).toBe(0o600);
    expect(directoryMode).toBe(0o700);
  });

  it("does not overwrite an existing key file", () => {
    const path = masterKeyPath();
    mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
    const key = Buffer.alloc(32, 0xef);
    const contents = key.toString("base64url") + "\n";
    writeFileSync(path, contents, { mode: 0o600 });

    expect(loadMasterKey()).toEqual(key);
    expect(readFileSync(path, "utf8")).toBe(contents);
  });

  it("resolves the configured path and the default path", () => {
    expect(masterKeyPath()).toBe(expectedConfigPath());

    const custom = join(tempDir, "custom.key");
    vi.stubEnv("GATEWAY_MASTER_KEY_FILE", `  ${custom}  `);
    expect(masterKeyPath()).toBe(custom);
  });

  it("fails when no config directory is available", () => {
    vi.stubEnv("APPDATA", "");
    vi.stubEnv("HOME", "");
    vi.stubEnv("XDG_CONFIG_HOME", "");
    expect(() => masterKeyPath()).toThrow();
    expect(() => loadMasterKey()).toThrow();
  });

  it("rejects a relative XDG config directory on unix", () => {
    if (process.platform === "win32" || process.platform === "darwin") {return;}
    vi.stubEnv("XDG_CONFIG_HOME", "relative");
    expect(() => masterKeyPath()).toThrow();
    expect(() => loadMasterKey()).toThrow();
  });
});
