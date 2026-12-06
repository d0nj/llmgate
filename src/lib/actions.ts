"use server";

import { revalidatePath } from "next/cache";
import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { z } from "zod";
import { adminRequest } from "./admin-api";
import {
  changeDashboardPassword,
  ensureDashboardPassword,
  verifyDashboardPassword,
} from "./dashboard-auth";
import {
  lockRemaining,
  loginAddress,
  recordFailure,
  resetFailures,
  resetUnknown,
  unknownDelayMs,
} from "./login-lockout";
import { getProviderPreset } from "./provider-presets";
import { createSession, destroySession, requireSession } from "./session";

export type ActionState = {
  ok?: boolean;
  error?: string;
  key?: string;
  count?: number;
  total?: number;
  removed?: number;
  priced?: number;
  pricingError?: string;
  scored?: number;
  benchmarkError?: string;
};

function field(formData: FormData, name: string): string {
  return String(formData.get(name) ?? "");
}

let passwordChecks: Promise<unknown> = Promise.resolve();
let passwordChangeChecks: Promise<unknown> = Promise.resolve();
let passwordChangeFailures = 0;
let passwordChangeLockUntil = 0;

type LoginOutcome =
  | { verified: true }
  | { verified: false; locked: number; remaining: number };

function attemptLogin(candidate: string, address: string): Promise<LoginOutcome> {
  const check = passwordChecks.then(async (): Promise<LoginOutcome> => {
    const locked = lockRemaining(address);

    if (locked > 0) {
      return { verified: false, locked, remaining: 0 };
    }

    if (address === "") {
      const delay = unknownDelayMs();

      if (delay > 0) {
        await new Promise<void>((resolve) => {
          setTimeout(resolve, delay);
        });
      }
    }

    if (await verifyDashboardPassword(candidate)) {
      resetFailures(address);
      resetUnknown();

      return { verified: true };
    }

    const remaining = recordFailure(address);
    const lock = lockRemaining(address);

    return { verified: false, locked: lock, remaining };
  });

  passwordChecks = check.catch(() => undefined);

  return check;
}

export async function login(_previous: ActionState, formData: FormData): Promise<ActionState> {
  const address = loginAddress(await headers(), process.env.TRUST_PROXY === "true");

  await ensureDashboardPassword();
  const candidate = String(formData.get("password") ?? "");
  const outcome = await attemptLogin(candidate, address);

  if (!outcome.verified) {
    if (outcome.locked > 0) {
      return { error: `Too many failed attempts. Try again in ${Math.ceil(outcome.locked / 1000)}s.` };
    }

    if (address === "") {
      return { error: "Invalid password." };
    }

    return {
      error: `Invalid password. ${outcome.remaining} attempt${outcome.remaining === 1 ? "" : "s"} left before lockout.`,
    };
  }

  await createSession();
  redirect("/");
}

export async function logout(): Promise<void> {
  await destroySession();
  redirect("/login");
}

export async function changePassword(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const newPassword = field(formData, "newPassword");

  if (newPassword !== field(formData, "confirmPassword")) {
    return { error: "Passwords do not match" };
  }

  const check = passwordChangeChecks.then(async () => {
    if (Date.now() < passwordChangeLockUntil) {
      return { ok: false as const, error: "Too many failed attempts. Try again later." };
    }

    const result = await changeDashboardPassword(field(formData, "currentPassword"), newPassword);

    if (result.ok) {
      passwordChangeFailures = 0;
    } else if (result.error === "Current password is incorrect") {
      passwordChangeFailures += 1;

      if (passwordChangeFailures >= 5) {
        passwordChangeFailures = 0;
        passwordChangeLockUntil = Date.now() + 30_000;
      }
    }

    return result;
  });

  passwordChangeChecks = check.catch(() => undefined);
  const result = await check;

  if (!result.ok) {
    return { error: result.error };
  }

  await createSession();
  revalidatePath("/system");

  return { ok: true };
}

const optionalNumber = (label: string) =>
  z
    .string()
    .trim()
    .optional()
    .default("")
    .refine((value) => value === "" || (Number.isFinite(Number(value)) && Number(value) >= 0), {
      message: `${label} must be a positive number`,
    })
    .transform((value) => (value === "" ? undefined : Number(value)));

const clientKeyResultSchema = z.object({
  key: z.string().optional(),
});

const syncModelsResultSchema = z.object({
  count: z.number().optional(),
  total: z.number().optional(),
  removed: z.number().optional(),
  priced: z.number().optional(),
  pricingError: z.string().optional(),
  scored: z.number().optional(),
  benchmarkError: z.string().optional(),
});

const expiryDays: Record<"30d" | "90d" | "1y", number> = {
  "30d": 30,
  "90d": 90,
  "1y": 365,
};

const createKeySchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(80, "Name is too long"),
  allowedModels: z
    .array(z.string().trim().min(1).max(200))
    .max(128)
    .transform((values) => [...new Set(values)]),
  monthlyBudgetUsd: optionalNumber("Budget"),
  rpmLimit: optionalNumber("RPM limit"),
  tpmLimit: optionalNumber("TPM limit"),
  expiresIn: z.enum(["never", "30d", "90d", "1y"]),
});

export async function createClientKey(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const parsed = createKeySchema.safeParse({
    name: field(formData, "name"),
    allowedModels: formData.getAll("allowedModels").map(String),
    monthlyBudgetUsd: field(formData, "monthlyBudgetUsd"),
    rpmLimit: field(formData, "rpmLimit"),
    tpmLimit: field(formData, "tpmLimit"),
    expiresIn: field(formData, "expiresIn") || "never",
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  const expiresAt =
    parsed.data.expiresIn === "never"
      ? undefined
      : new Date(
          Date.now() + expiryDays[parsed.data.expiresIn] * 24 * 60 * 60 * 1000,
        ).toISOString();

  const result = await adminRequest({
    action: "add-client-key",
    name: parsed.data.name,
    allowedModels: parsed.data.allowedModels,
    monthlyBudgetUsd: parsed.data.monthlyBudgetUsd,
    rpmLimit: parsed.data.rpmLimit,
    tpmLimit: parsed.data.tpmLimit,
    expiresAt,
  });

  if (!result.ok) {
    return { error: result.error };
  }

  const created = clientKeyResultSchema.safeParse(result.data);

  if (!created.success) {
    return { error: "Invalid client key response" };
  }

  revalidatePath("/keys");

  return { ok: true, key: created.data.key };
}

export async function revokeClientKey(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();
  const id = Number(formData.get("id"));

  if (!Number.isInteger(id) || id <= 0) {
    return { error: "Invalid client key" };
  }

  const result = await adminRequest({ action: "update-client-key", id, revoked: true });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/keys");

  return { ok: true };
}

const updateKeySchema = z.object({
  id: z.coerce.number().int().positive(),
  name: z.string().trim().min(1, "Name is required").max(80, "Name is too long"),
  allowedModels: z
    .array(z.string().trim().min(1).max(200))
    .max(128)
    .transform((values) => [...new Set(values)]),
  monthlyBudgetUsd: optionalNumber("Budget"),
  rpmLimit: optionalNumber("RPM limit"),
  tpmLimit: optionalNumber("TPM limit"),
  expiresIn: z.enum(["keep", "never", "30d", "90d", "1y"]),
});

export async function updateClientKey(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();

  const parsed = updateKeySchema.safeParse({
    id: field(formData, "id"),
    name: field(formData, "name"),
    allowedModels: formData.getAll("allowedModels").map(String),
    monthlyBudgetUsd: field(formData, "monthlyBudgetUsd"),
    rpmLimit: field(formData, "rpmLimit"),
    tpmLimit: field(formData, "tpmLimit"),
    expiresIn: field(formData, "expiresIn") || "keep",
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  const { monthlyBudgetUsd, rpmLimit, tpmLimit, expiresIn } = parsed.data;

  const result = await adminRequest({
    action: "update-client-key",
    id: parsed.data.id,
    name: parsed.data.name,
    allowedModels: parsed.data.allowedModels,
    monthlyBudgetUsd,
    clearBudget: monthlyBudgetUsd === undefined,
    rpmLimit,
    clearRpm: rpmLimit === undefined,
    tpmLimit,
    clearTpm: tpmLimit === undefined,
    expiresAt:
      expiresIn === "keep" || expiresIn === "never"
        ? undefined
        : new Date(Date.now() + expiryDays[expiresIn] * 24 * 60 * 60 * 1000).toISOString(),
    clearExpiry: expiresIn === "never",
  });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/keys");

  return { ok: true };
}

const strategySchema = z.enum(["ordered", "round-robin", "cheapest", "quality", "fastest", "custom"]);

const comboModels = z
  .string()
  .optional()
  .default("")
  .transform((value) =>
    value
      .split(/[\n,]+/)
      .map((part) => part.trim())
      .filter(Boolean),
  )
  .refine((models) => models.length > 0, { message: "Add at least one model" });

export async function saveCombo(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const parsed = z
    .object({
      name: z.string().trim().min(1, "Name is required").max(80),
      strategy: strategySchema,
      models: comboModels,
      minQuality: optionalNumber("Minimum intelligence"),
      maxBlendedPrice: optionalNumber("Maximum price"),
      minContextWindow: optionalNumber("Minimum context"),
    })
    .safeParse({
      name: field(formData, "name"),
      strategy: field(formData, "strategy"),
      models: field(formData, "models"),
      minQuality: field(formData, "minQuality"),
      maxBlendedPrice: field(formData, "maxBlendedPrice"),
      minContextWindow: field(formData, "minContextWindow"),
    });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  const capabilities = String(formData.get("capabilities") ?? "")
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean);

  const sortByRaw = String(formData.get("sortBy") ?? "");
  const sortBy = sortByRaw === "keep" ? "" : sortByRaw;
  const sortDesc = formData.get("sortDesc") === "on";

  const result = await adminRequest({
    action: "set-combo",
    name: parsed.data.name,
    strategy: parsed.data.strategy,
    models: parsed.data.models,
    config: {
      minQuality: parsed.data.minQuality,
      maxBlendedPrice: parsed.data.maxBlendedPrice,
      minContextWindow: parsed.data.minContextWindow,
      capabilities,
      sortBy,
      sortDesc,
    },
  });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/routing");

  return { ok: true };
}

export async function deleteCombo(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();
  const name = String(formData.get("name") ?? "").trim();

  if (!name) {
    return { error: "Combo name is required" };
  }

  const result = await adminRequest({ action: "delete-combo", name });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/routing");

  return { ok: true };
}

const providerKeySchema = z.object({
  provider: z.string().trim().min(1, "Provider is required"),
  keys: z
    .string()
    .transform((value) => [
      ...new Set(
        value
          .split(/\r?\n/)
          .map((key) => key.trim())
          .filter((key) => key.length > 0),
      ),
    ])
    .refine((keys) => keys.length > 0, "At least one API key is required"),
});

async function addProviderKeys(provider: string, keys: Array<string>): Promise<ActionState> {
  let added = 0;
  let firstError: string | undefined;

  for (const key of keys) {
    const result = await adminRequest({ action: "add-provider-key", provider, key });

    if (result.ok) {
      added += 1;
    } else if (firstError === undefined) {
      firstError = result.error;
    }
  }

  if (added > 0) {
    revalidatePath("/providers");
    revalidatePath(`/providers/${provider}`);
  }

  if (firstError !== undefined) {
    return { error: `Added ${added} of ${keys.length} keys. ${firstError}` };
  }

  return { ok: true, count: added };
}

function providerDefinition(preset: NonNullable<ReturnType<typeof getProviderPreset>>) {
  return {
    id: preset.id,
    alias: preset.id,
    displayName: preset.label,
    baseUrl: preset.baseUrl,
    format: preset.format,
    forceStream: preset.forceStream ?? false,
    auth: preset.auth,
    headers: preset.headers ?? {},
    models: preset.models,
    transports: preset.transports,
  };
}

export async function connectProvider(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const parsed = providerKeySchema.safeParse({
    provider: field(formData, "provider"),
    keys: field(formData, "keys"),
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  const preset = getProviderPreset(parsed.data.provider);

  if (!preset) {
    return { error: "Unknown provider" };
  }

  const [firstKey, ...remainingKeys] = parsed.data.keys;

  const result = await adminRequest({
    action: "connect-provider",
    provider: providerDefinition(preset),
    key: firstKey,
  });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/providers");
  revalidatePath(`/providers/${preset.id}`);

  if (remainingKeys.length === 0) {
    return { ok: true, count: 1 };
  }

  const added = await addProviderKeys(preset.id, remainingKeys);

  if (!added.ok) {
    return { error: `Provider connected. ${added.error}` };
  }

  return { ok: true, count: 1 + (added.count ?? 0) };
}

export async function addProviderKey(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const parsed = providerKeySchema.safeParse({
    provider: field(formData, "provider"),
    keys: field(formData, "keys"),
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  return addProviderKeys(parsed.data.provider, parsed.data.keys);
}

export async function deleteProviderKey(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();
  const id = Number(formData.get("id"));
  const provider = field(formData, "provider");

  if (!Number.isInteger(id) || id <= 0) {
    return { error: "Invalid provider key" };
  }

  const result = await adminRequest({ action: "delete-provider-key", id });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/providers");

  if (provider) {revalidatePath(`/providers/${provider}`);}

  return { ok: true };
}

export async function deleteProvider(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();
  const id = field(formData, "id").trim();

  if (!id) {
    return { error: "Provider is required" };
  }

  const result = await adminRequest({ action: "delete-provider", id });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/providers");
  redirect("/providers");
}

const customProviderSchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(80),
  prefix: z
    .string()
    .trim()
    .toLowerCase()
    .regex(/^[a-z0-9][a-z0-9-]*$/, "Use lowercase letters, numbers and dashes"),
  format: z.enum(["chat", "responses", "claude"]),
  baseUrl: z
    .string()
    .trim()
    .refine((value) => {
      try {
        const url = new URL(value);

        return url.protocol === "http:" || url.protocol === "https:";
      } catch {
        return false;
      }
    }, "Enter a valid http(s) base URL"),
});

function customEndpoint(baseUrl: string, format: "chat" | "responses" | "claude"): string {
  const suffix = format === "claude" ? "/messages" : format === "responses" ? "/responses" : "/chat/completions";

  const trimmed = baseUrl
    .trim()
    .replace(/\/+$/, "")
    .replace(/\/(chat\/completions|messages|responses)$/i, "");

  const parsed = new URL(trimmed);
  parsed.pathname = parsed.pathname === "/" ? `/v1${suffix}` : `${parsed.pathname.replace(/\/+$/, "")}${suffix}`;
  parsed.search = "";
  parsed.hash = "";

  return parsed.toString();
}

export async function saveCustomProvider(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();

  const parsed = customProviderSchema.safeParse({
    name: field(formData, "name"),
    prefix: field(formData, "prefix"),
    format: field(formData, "format"),
    baseUrl: field(formData, "baseUrl"),
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  if (getProviderPreset(parsed.data.prefix)) {
    return { error: "That prefix is reserved by a built-in provider" };
  }

  const anthropic = parsed.data.format === "claude";

  const provider = {
    id: parsed.data.prefix,
    alias: parsed.data.prefix,
    displayName: parsed.data.name,
    baseUrl: customEndpoint(parsed.data.baseUrl, parsed.data.format),
    format: anthropic ? "claude" : parsed.data.format === "responses" ? "openai-responses" : "openai",
    forceStream: false,
    auth: anthropic
      ? { header: "x-api-key", scheme: "raw" }
      : { header: "Authorization", scheme: "bearer" },
    headers: anthropic ? { "anthropic-version": "2023-06-01" } : {},
    models: [],
  };

  const created = await adminRequest({ action: "set-provider", provider });

  if (!created.ok) {
    return { error: created.error };
  }

  revalidatePath("/providers");
  revalidatePath(`/providers/${provider.id}`);
  redirect(`/providers/${provider.id}`);
}

const requiredNumber = (label: string, integer = false) =>
  z
    .string()
    .trim()
    .default("")
    .refine(
      (value) =>
        value === "" ||
        (Number.isFinite(Number(value)) &&
          Number(value) >= 0 &&
          (!integer || Number.isInteger(Number(value)))),
      { message: `${label} must be a non-negative ${integer ? "integer" : "number"}` },
    )
    .transform((value) => (value === "" ? 0 : Number(value)));

const updateModelSchema = z.object({
  provider: z.string().trim().min(1),
  id: z.string().trim().min(1),
  name: z.string().trim().max(120).default(""),
  upstreamId: z.string().trim().max(200).default(""),
  targetFormat: z.enum(["inherit", "openai", "claude", "gemini", "openai-responses"]),
  capabilities: z.array(z.string().trim().min(1)).max(32),
  inputPrice: requiredNumber("Input price"),
  outputPrice: requiredNumber("Output price"),
  cachedInputPrice: requiredNumber("Cached input price"),
  contextWindow: requiredNumber("Context window", true),
  maxOutputTokens: requiredNumber("Max output tokens", true),
  intelligenceIndex: requiredNumber("Intelligence index"),
});

export async function updateModel(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const parsed = updateModelSchema.safeParse({
    provider: field(formData, "provider"),
    id: field(formData, "id"),
    name: field(formData, "name"),
    upstreamId: field(formData, "upstreamId"),
    targetFormat: field(formData, "targetFormat"),
    capabilities: Array.from(new Set(formData.getAll("capabilities").map(String))).filter(Boolean),
    inputPrice: field(formData, "inputPrice"),
    outputPrice: field(formData, "outputPrice"),
    cachedInputPrice: field(formData, "cachedInputPrice"),
    contextWindow: field(formData, "contextWindow"),
    maxOutputTokens: field(formData, "maxOutputTokens"),
    intelligenceIndex: field(formData, "intelligenceIndex"),
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  const result = await adminRequest({
    action: "update-model",
    provider: parsed.data.provider,
    model: parsed.data.id,
    name: parsed.data.name || parsed.data.id,
    upstreamId: parsed.data.upstreamId,
    targetFormat: parsed.data.targetFormat === "inherit" ? "" : parsed.data.targetFormat,
    capabilities: parsed.data.capabilities,
    inputPrice: parsed.data.inputPrice,
    outputPrice: parsed.data.outputPrice,
    cachedInputPrice: parsed.data.cachedInputPrice,
    contextWindow: parsed.data.contextWindow,
    maxOutputTokens: parsed.data.maxOutputTokens,
    intelligenceIndex: parsed.data.intelligenceIndex,
    manualOverride: formData.get("lock") === "on",
  });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath(`/providers/${parsed.data.provider}`);

  return { ok: true };
}

export async function syncProviderModels(_previous: ActionState, formData: FormData): Promise<ActionState> {
  await requireSession();

  const provider = field(formData, "provider").trim();

  if (!provider) {
    return { error: "Provider is required" };
  }

  const result = await adminRequest({ action: "sync-models", provider });

  if (!result.ok) {
    return { error: result.error };
  }

  const synced = syncModelsResultSchema.safeParse(result.data);

  if (!synced.success) {
    return { error: "Invalid sync response" };
  }

  revalidatePath("/providers");
  revalidatePath(`/providers/${provider}`);

  return {
    ok: true,
    count: synced.data.count ?? 0,
    total: synced.data.total ?? 0,
    removed: synced.data.removed ?? 0,
    priced: synced.data.priced ?? 0,
    pricingError: synced.data.pricingError,
    scored: synced.data.scored ?? 0,
    benchmarkError: synced.data.benchmarkError,
  };
}

const saveSettingsSchema = z.object({
  requestTimeout: z.string().trim().min(1, "Request timeout is required").optional(),
  ttfbTimeout: z.string().trim().min(1, "TTFB timeout is required").optional(),
  streamIdleTimeout: z.string().trim().min(1, "Stream idle timeout is required").optional(),
  streamHeartbeatInterval: z
    .string()
    .trim()
    .min(1, "Stream heartbeat interval is required")
    .optional(),
  maxAttempts: z.coerce
    .number()
    .int()
    .min(1, "Max attempts must be between 1 and 32")
    .max(32, "Max attempts must be between 1 and 32")
    .optional(),
  corsOrigins: z.string().trim().optional(),
  allowProviderServerTools: z
    .enum(["true", "false"])
    .transform((value) => value === "true")
    .optional(),
  disableApiKeyAuth: z
    .enum(["true", "false"])
    .transform((value) => value === "true")
    .optional(),
  usageRetentionDays: z.coerce
    .number()
    .int()
    .min(40, "Usage retention must be between 40 and 3650 days")
    .max(3650, "Usage retention must be between 40 and 3650 days")
    .optional(),
});

export async function saveSettings(
  _previous: ActionState,
  formData: FormData,
): Promise<ActionState> {
  await requireSession();

  const parsed = saveSettingsSchema.safeParse({
    requestTimeout: formData.has("requestTimeout") ? field(formData, "requestTimeout") : undefined,
    ttfbTimeout: formData.has("ttfbTimeout") ? field(formData, "ttfbTimeout") : undefined,
    streamIdleTimeout: formData.has("streamIdleTimeout")
      ? field(formData, "streamIdleTimeout")
      : undefined,
    streamHeartbeatInterval: formData.has("streamHeartbeatInterval")
      ? field(formData, "streamHeartbeatInterval")
      : undefined,
    maxAttempts: formData.has("maxAttempts") ? field(formData, "maxAttempts") : undefined,
    corsOrigins: formData.has("corsOrigins") ? field(formData, "corsOrigins") : undefined,
    allowProviderServerTools: formData.has("allowProviderServerTools")
      ? field(formData, "allowProviderServerTools")
      : undefined,
    disableApiKeyAuth: formData.has("disableApiKeyAuth")
      ? field(formData, "disableApiKeyAuth")
      : undefined,
    usageRetentionDays: formData.has("usageRetentionDays")
      ? field(formData, "usageRetentionDays")
      : undefined,
  });

  if (!parsed.success) {
    return { error: parsed.error.issues[0]?.message ?? "Invalid input" };
  }

  if (Object.values(parsed.data).every((value) => value === undefined)) {
    return { error: "No settings to update" };
  }

  const result = await adminRequest({ action: "set-settings", ...parsed.data });

  if (!result.ok) {
    return { error: result.error };
  }

  revalidatePath("/settings");

  return { ok: true };
}

export async function resetSettings(): Promise<void> {
  await requireSession();
  await adminRequest({ action: "reset-settings" });
  revalidatePath("/settings");
}
