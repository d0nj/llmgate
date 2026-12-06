import { index, integer, primaryKey, real, sqliteTable, text, uniqueIndex } from "drizzle-orm/sqlite-core";

export const settings = sqliteTable("settings", {
  key: text("key").primaryKey(),
  value: text("value").notNull(),
});

export const providers = sqliteTable("providers", {
  id: text("id").primaryKey(),
});

export const providerConfigs = sqliteTable("provider_configs", {
  providerId: text("provider_id")
    .primaryKey()
    .references(() => providers.id, { onDelete: "cascade" }),
  config: text("config").notNull(),
});

export const providerKeys = sqliteTable(
  "provider_keys",
  {
    id: integer("id").primaryKey({ autoIncrement: true }),
    providerId: text("provider_id")
      .notNull()
      .references(() => providers.id, { onDelete: "cascade" }),
    key: text("key").notNull(),
    cooldownUntil: integer("cooldown_until").notNull().default(0),
    backoffLevel: integer("backoff_level").notNull().default(0),
    lastUsed: integer("last_used").notNull().default(0),
  },
  (table) => [uniqueIndex("provider_keys_provider_key").on(table.providerId, table.key)],
);

export const clientKeys = sqliteTable("client_keys", {
  id: integer("id").primaryKey({ autoIncrement: true }),
  name: text("name").notNull().default(""),
  keyHash: text("key_hash").notNull().unique(),
  prefix: text("prefix").notNull(),
  allowedModels: text("allowed_models").notNull().default("[]"),
  monthlyBudgetUsd: real("monthly_budget_usd"),
  rpmLimit: integer("rpm_limit"),
  tpmLimit: integer("tpm_limit"),
  expiresAt: integer("expires_at"),
  createdAt: integer("created_at").notNull().default(0),
  lastUsedAt: integer("last_used_at").notNull().default(0),
  revoked: integer("revoked").notNull().default(0),
});

export const aliases = sqliteTable("aliases", {
  alias: text("alias").primaryKey(),
  target: text("target").notNull(),
});

export const combos = sqliteTable("combos", {
  name: text("name").primaryKey(),
  strategy: text("strategy").notNull().default("fallback"),
  config: text("config").notNull().default("{}"),
});

export const comboModels = sqliteTable(
  "combo_models",
  {
    comboName: text("combo_name")
      .notNull()
      .references(() => combos.name, { onDelete: "cascade" }),
    position: integer("position").notNull(),
    model: text("model").notNull(),
  },
  (table) => [primaryKey({ columns: [table.comboName, table.position] })],
);

export const requestAttempts = sqliteTable(
  "request_attempts",
  {
    requestId: text("request_id").notNull(),
    attempt: integer("attempt").notNull(),
    providerId: text("provider_id").notNull().default(""),
    model: text("model").notNull().default(""),
    keyId: integer("key_id"),
    status: integer("status").notNull().default(0),
    outcome: text("outcome").notNull().default(""),
    errorClass: text("error_class").notNull().default(""),
    latencyMs: integer("latency_ms").notNull().default(0),
    ttfbMs: integer("ttfb_ms").notNull().default(0),
    retryAfterMs: integer("retry_after_ms").notNull().default(0),
    error: text("error"),
    createdAt: integer("created_at").notNull().default(0),
  },
  (table) => [
    primaryKey({ columns: [table.requestId, table.attempt] }),
    index("request_attempts_created_at").on(table.createdAt),
  ],
);

export const usageEvents = sqliteTable(
  "usage_events",
  {
    id: text("id").primaryKey(),
    createdAt: integer("created_at").notNull(),
    clientKeyId: integer("client_key_id"),
    providerId: text("provider_id").notNull().default(""),
    model: text("model").notNull().default(""),
    requestedModel: text("requested_model").notNull().default(""),
    strategy: text("strategy").notNull().default(""),
    status: integer("status").notNull(),
    promptTokens: integer("prompt_tokens").notNull().default(0),
    completionTokens: integer("completion_tokens").notNull().default(0),
    cachedTokens: integer("cached_tokens").notNull().default(0),
    costUsd: real("cost_usd").notNull().default(0),
    latencyMs: integer("latency_ms").notNull().default(0),
    stream: integer("stream").notNull().default(0),
    estimated: integer("estimated").notNull().default(0),
    fallback: integer("fallback").notNull().default(0),
    error: text("error"),
    sessionId: text("session_id"),
  },
  (table) => [
    index("usage_events_created_at").on(table.createdAt),
    index("usage_events_client_key").on(table.clientKeyId, table.createdAt),
    index("usage_events_requested_model").on(table.requestedModel, table.createdAt),
  ],
);
