import "server-only";
import { createCipheriv, createDecipheriv, createHmac, randomBytes } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, isAbsolute, join } from "node:path";

const KEY_BYTES = 32;
const NONCE_BYTES = 12;
const TAG_BYTES = 16;
const SEALED_PREFIX = "sealed:v1:";
const MASTER_KEY_ENV = "GATEWAY_MASTER_KEY";
const MASTER_KEY_FILE_ENV = "GATEWAY_MASTER_KEY_FILE";

function errorMessage(error: unknown): string {
  if (typeof error === "object" && error !== null && "message" in error) {
    return String(error.message);
  }

  return String(error);
}

function errorCode(error: unknown): string | undefined {
  if (typeof error === "object" && error !== null && "code" in error && typeof error.code === "string") {
    return error.code;
  }

  return undefined;
}

function requireKey(key: Buffer): void {
  if (!Buffer.isBuffer(key) || key.length !== KEY_BYTES) {
    throw new Error(`seal: master key must be ${KEY_BYTES} bytes`);
  }
}

function invalidSealed(): Error {
  return new Error("seal: sealed value cannot be opened");
}

function hmacHex(key: Buffer, message: string): string {
  requireKey(key);

  return createHmac("sha256", key).update(message).digest("hex");
}

export function keyCheck(key: Buffer): string {
  return hmacHex(key, "llmgate/key-check/v1");
}

export function seal(key: Buffer, plaintext: Buffer | string, aad: string): string {
  requireKey(key);

  return sealWithNonce(key, randomBytes(NONCE_BYTES), plaintext, aad);
}

export function sealWithNonce(
  key: Buffer,
  nonce: Buffer,
  plaintext: Buffer | string,
  aad: string,
): string {
  requireKey(key);

  if (!Buffer.isBuffer(nonce) || nonce.length !== NONCE_BYTES) {
    throw new Error(`seal: nonce must be ${NONCE_BYTES} bytes`);
  }

  const cipher = createCipheriv("aes-256-gcm", key, nonce);
  cipher.setAAD(Buffer.from(aad, "utf8"));

  const body = Buffer.concat([
    cipher.update(Buffer.isBuffer(plaintext) ? plaintext : Buffer.from(plaintext, "utf8")),
    cipher.final(),
  ]);

  const tag = cipher.getAuthTag();

  if (tag.length !== TAG_BYTES) {
    throw new Error(`seal: authentication tag must be ${TAG_BYTES} bytes`);
  }

  return SEALED_PREFIX + Buffer.concat([Buffer.from(nonce), body, tag]).toString("base64url");
}

export function open(key: Buffer, sealed: string, aad: string): Buffer {
  requireKey(key);

  if (!sealed.startsWith(SEALED_PREFIX)) {
    throw invalidSealed();
  }

  let payload: Buffer;

  try {
    payload = decodeCanonicalBase64Url(sealed.slice(SEALED_PREFIX.length));
  } catch {
    throw invalidSealed();
  }

  if (payload.length < NONCE_BYTES + TAG_BYTES) {
    throw invalidSealed();
  }

  try {
    const nonce = payload.subarray(0, NONCE_BYTES);
    const tag = payload.subarray(payload.length - TAG_BYTES);
    const body = payload.subarray(NONCE_BYTES, payload.length - TAG_BYTES);
    const decipher = createDecipheriv("aes-256-gcm", key, nonce);
    decipher.setAAD(Buffer.from(aad, "utf8"));
    decipher.setAuthTag(tag);

    return Buffer.concat([decipher.update(body), decipher.final()]);
  } catch {
    throw invalidSealed();
  }
}

export function fingerprint(key: Buffer, providerID: string, plaintext: string): string {
  return hmacHex(key, `llmgate/provider-key-fingerprint/v1:${providerID}:${plaintext}`);
}

export function deriveSessionSecret(key: Buffer): string {
  return hmacHex(key, "llmgate/session-secret/v1");
}

export function masterKeyPath(): string {
  const configured = process.env[MASTER_KEY_FILE_ENV]?.trim();

  if (configured) {return configured;}

  return join(userConfigDir(), "llmgate", "master.key");
}

export function loadMasterKey(): Buffer {
  const inline = process.env[MASTER_KEY_ENV]?.trim();

  if (inline) {
    return decodeMasterKey(inline, MASTER_KEY_ENV);
  }

  const configured = Boolean(process.env[MASTER_KEY_FILE_ENV]?.trim());
  const file = masterKeyPath();
  let contents: string;

  try {
    contents = readFileSync(file, "utf8");
  } catch (error) {
    // SAFETY: Node's fs API rejects with an ErrnoException whose code is a string on failure.
    if (!configured && errorCode(error) === "ENOENT") {
      return generateMasterKey(file);
    }

    // SAFETY: Node's fs API rejects with Error instances, which always carry a message.
    throw new Error(`seal: read master key file ${file}: ${errorMessage(error)}`, { cause: error });
  }

  return decodeMasterKey(contents, file);
}

function generateMasterKey(file: string): Buffer {
  const dir = dirname(file);

  try {
    mkdirSync(dir, { recursive: true, mode: 0o700 });
  } catch (error) {
    // SAFETY: Node's mkdirSync rejects with Error instances, which always carry a message.
    throw new Error(`seal: create master key directory ${dir}: ${errorMessage(error)}`, { cause: error });
  }

  const key = randomBytes(KEY_BYTES);

  try {
    writeFileSync(file, key.toString("base64url"), { flag: "wx", mode: 0o600 });

    return key;
  } catch (error) {
    // SAFETY: Node's fs API rejects with an ErrnoException whose code is a string on failure.
    if (errorCode(error) === "EEXIST") {
      return decodeMasterKey(readFileSync(file, "utf8"), file);
    }

    // SAFETY: Node's fs API rejects with Error instances, which always carry a message.
    throw new Error(`seal: create master key file ${file}: ${errorMessage(error)}`, { cause: error });
  }
}

function decodeMasterKey(text: string, source: string): Buffer {
  const value = text.trim();

  if (!value) {
    throw new Error(`seal: master key from ${source} is empty`);
  }

  if (/^[0-9a-fA-F]{64}$/.test(value)) {
    return Buffer.from(value, "hex");
  }

  const encoded = /^([A-Za-z0-9_-]{43})=?$/.exec(value);

  if (encoded) {
    const key = Buffer.from(encoded[1], "base64url");

    if (key.length === KEY_BYTES && key.toString("base64url") === encoded[1]) {
      return key;
    }
  }

  throw new Error(`seal: master key from ${source} must be ${KEY_BYTES} bytes encoded as base64url or hex`);
}

function decodeCanonicalBase64Url(value: string): Buffer {
  if (!/^[A-Za-z0-9_-]+$/.test(value)) {
    throw invalidSealed();
  }

  const decoded = Buffer.from(value, "base64url");

  if (decoded.toString("base64url") !== value) {
    throw invalidSealed();
  }

  return decoded;
}

function userConfigDir(): string {
  if (process.platform === "win32") {
    const dir = process.env.APPDATA;

    if (!dir) {throw new Error("seal: APPDATA is not defined");}

    return dir;
  }

  if (process.platform === "darwin") {
    const home = process.env.HOME;

    if (!home) {throw new Error("seal: HOME is not defined");}

    return join(home, "Library", "Application Support");
  }

  const xdg = process.env.XDG_CONFIG_HOME;

  if (xdg) {
    if (!isAbsolute(xdg)) {
      throw new Error("seal: path in XDG_CONFIG_HOME is relative");
    }

    return xdg;
  }

  const home = process.env.HOME;

  if (!home) {throw new Error("seal: neither XDG_CONFIG_HOME nor HOME is defined");}

  return join(home, ".config");
}
