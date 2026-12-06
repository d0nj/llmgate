import { execSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { existsSync, mkdirSync, rmSync } from "node:fs";
import { dirname, resolve } from "node:path";
import Database from "better-sqlite3";
import { hashSync } from "bcryptjs";

const DEMO_PASSWORD = "llmgate-demo";
const DAY_MS = 24 * 60 * 60 * 1000;

const dbPath = resolve(process.env.GATEWAY_DB ?? "data/llmgate-demo.db");
const realPath = resolve("data/llmgate.db");

if (dbPath === realPath) {
  process.stderr.write("Refusing to seed the real database at data/llmgate.db.\n");
  process.exit(1);
}

if (!process.argv.includes("--force")) {
  for (const suffix of ["", "-wal", "-shm"]) {
    if (existsSync(dbPath + suffix)) {
      process.stderr.write(
        `${dbPath} already exists. Pass --force to replace it with fresh demo data.\n`,
      );
      process.exit(1);
    }
  }
}

mkdirSync(dirname(dbPath), { recursive: true });

for (const suffix of ["", "-wal", "-shm"]) {
  rmSync(dbPath + suffix, { force: true });
}

execSync("npx drizzle-kit migrate", {
  env: { ...process.env, GATEWAY_DB: dbPath },
  stdio: "inherit",
});

const db = new Database(dbPath);
db.pragma("journal_mode = WAL");
db.pragma("foreign_keys = ON");

const model = (
  id,
  name,
  contextWindow,
  maxOutputTokens,
  inputPrice,
  outputPrice,
  cachedInputPrice,
  intelligenceIndex,
  speed,
  capabilities = ["tools", "vision", "reasoning"],
) => ({
  id,
  name,
  kind: "llm",
  contextWindow,
  maxOutputTokens,
  capabilities,
  inputPrice,
  outputPrice,
  cachedInputPrice,
  intelligenceIndex,
  speed,
});

const providers = [
  {
    id: "openai",
    displayName: "OpenAI",
    baseUrl: "https://api.openai.com/v1/chat/completions",
    format: "openai",
    forceStream: true,
    auth: { header: "Authorization", scheme: "bearer" },
    headers: {},
    models: [
      model("gpt-6.2-astra", "GPT-6.2 Astra", 1_050_000, 128_000, 8, 40, 0.4, 87.1, 58),
      model("gpt-6.2-sol", "GPT-6.2 Sol", 1_050_000, 128_000, 2, 10, 0.1, 83.1, 96),
      model("gpt-6.1-terra", "GPT-6.1 Terra", 1_050_000, 128_000, 1, 5, 0.05, 76.7, 142),
      model("gpt-6-luna", "GPT-6 Luna", 1_050_000, 128_000, 0.1, 0.5, 0.01, 54.9, 248),
    ],
  },
  {
    id: "anthropic",
    displayName: "Anthropic",
    baseUrl: "https://api.anthropic.com/v1/messages",
    format: "claude",
    auth: { header: "x-api-key", scheme: "raw" },
    headers: { "anthropic-version": "2023-06-01" },
    models: [
      model("claude-fable-5-2", "Claude Fable 5.2", 1_000_000, 128_000, 8, 40, 0.2, 86.4, 52),
      model("claude-opus-5-5", "Claude Opus 5.5", 1_000_000, 128_000, 4, 20, 0.2, 84.8, 64),
      model("claude-sonnet-5-5", "Claude Sonnet 5.5", 1_000_000, 128_000, 2, 10, 0.1, 80.6, 108),
      model("claude-haiku-5-5", "Claude Haiku 5.5", 1_000_000, 128_000, 0.1, 0.5, 0.01, 62.3, 214),
    ],
  },
  {
    id: "gemini",
    displayName: "Google Gemini",
    baseUrl: "https://generativelanguage.googleapis.com/v1beta/models",
    format: "gemini",
    auth: { header: "x-goog-api-key", scheme: "raw" },
    headers: {},
    models: [
      model("gemini-4-carbon", "Gemini 4 Carbon", 1_048_576, 65_536, 4, 20, 0.2, 82.9, 88),
      model("gemini-4-neon", "Gemini 4 Neon", 1_048_576, 65_536, 3, 15, 0.15, 81.2, 126),
      model("gemini-4-hydrogen", "Gemini 4 Hydrogen", 1_048_576, 65_536, 1.5, 7.5, 0.075, 77.8, 168),
      model("gemini-3.8-flash", "Gemini 3.8 Flash", 1_048_576, 65_536, 0.75, 3.75, 0.075, 71.5, 236),
    ],
  },
  {
    id: "groq",
    displayName: "Groq",
    baseUrl: "https://api.groq.com/openai/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    headers: {},
    models: [
      model("qwen/qwen3.8-27b", "Qwen3.8 27B", 131_072, 16_384, 0.8, 4, 0, 72.4, 450),
      model("openai/gpt-oss-120b", "GPT OSS 120B", 131_072, 65_536, 0.33, 0.71, 0.17, 66.1, 500, [
        "tools",
        "reasoning",
      ]),
      model("openai/gpt-oss-20b", "GPT OSS 20B", 131_072, 65_536, 0.17, 0.36, 0.09, 55.7, 980, [
        "tools",
        "reasoning",
      ]),
    ],
  },
  {
    id: "deepseek",
    displayName: "DeepSeek",
    baseUrl: "https://api.deepseek.com/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    headers: {},
    models: [
      model("deepseek-v4-pro", "DeepSeek V4 Pro", 1_048_576, 393_216, 1.32, 3.96, 0.044, 79.3, 62, [
        "tools",
        "reasoning",
      ]),
      model("deepseek-flash", "DeepSeek V4.1 Flash", 1_048_576, 393_216, 0.3, 1.2, 0.006, 68.9, 184),
    ],
  },
];

const combos = [
  {
    name: "smart",
    strategy: "quality",
    models: [
      "openai/gpt-6.2-astra",
      "anthropic/claude-opus-5-5",
      "gemini/gemini-4-carbon",
      "anthropic/claude-fable-5-2",
    ],
  },
  {
    name: "fast",
    strategy: "fastest",
    models: [
      "groq/openai/gpt-oss-20b",
      "groq/openai/gpt-oss-120b",
      "gemini/gemini-3.8-flash",
      "openai/gpt-6-luna",
    ],
  },
  {
    name: "cheap",
    strategy: "cheapest",
    models: [
      "deepseek/deepseek-flash",
      "openai/gpt-6-luna",
      "anthropic/claude-haiku-5-5",
      "gemini/gemini-3.8-flash",
    ],
  },
  {
    name: "failover",
    strategy: "ordered",
    models: [
      "openai/gpt-6.2-sol",
      "anthropic/claude-sonnet-5-5",
      "gemini/gemini-4-neon",
    ],
  },
];

const clientKeys = [
  {
    name: "Production",
    key: "sk-llmgate-" + randomBytes(24).toString("hex"),
    allowedModels: ["smart", "fast", "openai/*", "anthropic/*"],
    monthlyBudgetUsd: 500,
    rpmLimit: 600,
    tpmLimit: 2_000_000,
    createdAt: Date.now() - 92 * DAY_MS,
    lastUsedAt: Date.now() - 2 * 60 * 1000,
  },
  {
    name: "Staging",
    key: "sk-llmgate-" + randomBytes(24).toString("hex"),
    allowedModels: ["*"],
    monthlyBudgetUsd: 100,
    rpmLimit: 120,
    tpmLimit: 400_000,
    createdAt: Date.now() - 61 * DAY_MS,
    lastUsedAt: Date.now() - 11 * 60 * 1000,
  },
  {
    name: "Playground",
    key: "sk-llmgate-" + randomBytes(24).toString("hex"),
    allowedModels: ["cheap", "fast", "gemini/*"],
    monthlyBudgetUsd: null,
    rpmLimit: 30,
    tpmLimit: 60_000,
    createdAt: Date.now() - 24 * DAY_MS,
    lastUsedAt: Date.now() - 38 * 60 * 1000,
  },
  {
    name: "Data pipeline",
    key: "sk-llmgate-" + randomBytes(24).toString("hex"),
    allowedModels: ["cheap", "deepseek/*"],
    monthlyBudgetUsd: 50,
    rpmLimit: null,
    tpmLimit: 1_000_000,
    createdAt: Date.now() - 14 * DAY_MS,
    lastUsedAt: Date.now() - 6 * 60 * 1000,
  },
];

const usageModels = [
  { provider: "openai", id: "gpt-6.2-sol", input: 2, output: 10, cached: 0.1, weight: 15, latency: 2100 },
  { provider: "openai", id: "gpt-6.1-terra", input: 1, output: 5, cached: 0.05, weight: 9, latency: 1400 },
  { provider: "openai", id: "gpt-6-luna", input: 0.1, output: 0.5, cached: 0.01, weight: 10, latency: 700 },
  { provider: "openai", id: "gpt-6.2-astra", input: 8, output: 40, cached: 0.4, weight: 4, latency: 3200 },
  { provider: "anthropic", id: "claude-sonnet-5-5", input: 2, output: 10, cached: 0.1, weight: 13, latency: 1800 },
  { provider: "anthropic", id: "claude-opus-5-5", input: 4, output: 20, cached: 0.2, weight: 5, latency: 2600 },
  { provider: "anthropic", id: "claude-haiku-5-5", input: 0.1, output: 0.5, cached: 0.01, weight: 8, latency: 650 },
  { provider: "anthropic", id: "claude-fable-5-2", input: 8, output: 40, cached: 0.2, weight: 2, latency: 3000 },
  { provider: "gemini", id: "gemini-4-hydrogen", input: 1.5, output: 7.5, cached: 0.075, weight: 7, latency: 1100 },
  { provider: "gemini", id: "gemini-3.8-flash", input: 0.75, output: 3.75, cached: 0.075, weight: 9, latency: 700 },
  { provider: "gemini", id: "gemini-4-neon", input: 3, output: 15, cached: 0.15, weight: 5, latency: 1800 },
  { provider: "gemini", id: "gemini-4-carbon", input: 4, output: 20, cached: 0.2, weight: 3, latency: 2400 },
  { provider: "groq", id: "openai/gpt-oss-120b", input: 0.33, output: 0.71, cached: 0.17, weight: 4, latency: 500 },
  { provider: "groq", id: "openai/gpt-oss-20b", input: 0.17, output: 0.36, cached: 0.09, weight: 5, latency: 350 },
  { provider: "groq", id: "qwen/qwen3.8-27b", input: 0.8, output: 4, cached: 0, weight: 2, latency: 500 },
  { provider: "deepseek", id: "deepseek-flash", input: 0.3, output: 1.2, cached: 0.006, weight: 6, latency: 800 },
  { provider: "deepseek", id: "deepseek-v4-pro", input: 1.32, output: 3.96, cached: 0.044, weight: 3, latency: 1600 },
];

const comboMeta = new Map(
  combos.map((combo) => [
    combo.name,
    {
      strategy: combo.strategy,
      members: combo.models.map((value) => {
        const [provider, ...rest] = value.split("/");
        return { provider, id: rest.join("/") };
      }),
    },
  ]),
);

function pickWeighted(items, weightKey = "weight") {
  const total = items.reduce((sum, item) => sum + item[weightKey], 0);
  let value = Math.random() * total;
  for (const item of items) {
    value -= item[weightKey];
    if (value <= 0) {
      return item;
    }
  }
  return items.at(-1);
}

function usageFor(provider, id) {
  return usageModels.find((entry) => entry.provider === provider && entry.id === id);
}

function makeEvent({
  createdAt,
  requestedModel,
  strategy,
  provider,
  modelId,
  clientKeyId,
  fallback = 0,
  status = 200,
  latencyMs,
  prompt,
  completion,
  cached,
}) {
  const pricing = usageFor(provider, modelId);
  const promptTokens = prompt ?? Math.round(8000 + Math.random() * 26_000);
  const completionTokens = completion ?? Math.round(800 + Math.random() * 3700);
  const cachedTokens =
    cached ?? Math.round(promptTokens * (0.2 + Math.random() * 0.25));
  const failed = status !== 200;
  const cost = failed
    ? 0
    : ((promptTokens - cachedTokens) * pricing.input +
        cachedTokens * pricing.cached +
        completionTokens * pricing.output) /
      1_000_000;

  return {
    id: "evt_" + randomBytes(10).toString("hex"),
    createdAt,
    clientKeyId,
    providerId: provider,
    model: modelId,
    requestedModel,
    strategy,
    status,
    promptTokens: failed ? 0 : promptTokens,
    completionTokens: failed ? 0 : completionTokens,
    cachedTokens: failed ? 0 : cachedTokens,
    costUsd: Number(cost.toFixed(6)),
    latencyMs: failed ? Math.round(120 + Math.random() * 600) : Math.round(latencyMs ?? pricing.latency * (0.7 + Math.random() * 0.7)),
    stream: Math.random() < 0.62 ? 1 : 0,
    estimated: 0,
    fallback,
    error:
      status === 429
        ? "upstream rate limited"
        : status === 500
          ? "upstream server error"
          : status === 404
            ? "model unavailable"
            : null,
    sessionId: Math.random() < 0.4 ? "sess_" + randomBytes(8).toString("hex") : null,
  };
}

const insert = db.transaction(() => {
  const addProvider = db.prepare("INSERT INTO providers(id) VALUES (?)");
  const addConfig = db.prepare("INSERT INTO provider_configs(provider_id, config) VALUES (?, ?)");
  const addKey = db.prepare(
    "INSERT INTO provider_keys(provider_id, key, last_used) VALUES (?, ?, ?)",
  );

  for (const provider of providers) {
    addProvider.run(provider.id);
    addConfig.run(
      provider.id,
      JSON.stringify({
        id: provider.id,
        alias: provider.id,
        displayName: provider.displayName,
        baseUrl: provider.baseUrl,
        format: provider.format,
        forceStream: provider.forceStream ?? false,
        auth: provider.auth,
        headers: provider.headers,
        models: provider.models,
      }),
    );

    const keyCount = provider.id === "openai" || provider.id === "anthropic" ? 3 : 2;
    for (let index = 1; index <= keyCount; index += 1) {
      addKey.run(
        provider.id,
        `demo-${provider.id}-key-${index}-${randomBytes(4).toString("hex")}`,
        Date.now() - Math.round(Math.random() * 30 * 60 * 1000),
      );
    }
  }

  const addCombo = db.prepare("INSERT INTO combos(name, strategy, config) VALUES (?, ?, '{}')");
  const addMember = db.prepare(
    "INSERT INTO combo_models(combo_name, position, model) VALUES (?, ?, ?)",
  );

  for (const combo of combos) {
    addCombo.run(combo.name, combo.strategy);
    combo.models.forEach((value, position) => addMember.run(combo.name, position, value));
  }

  const addClientKey = db.prepare(`
    INSERT INTO client_keys(name, key_hash, prefix, allowed_models, monthly_budget_usd, rpm_limit, tpm_limit, expires_at, created_at, last_used_at, revoked)
    VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, 0)
  `);

  const clientKeyIds = [];

  for (const entry of clientKeys) {
    const prefix = entry.key.slice(0, 12) + "…";
    const result = addClientKey.run(
      entry.name,
      "sha512:" + createHash("sha512").update(entry.key).digest("hex"),
      prefix,
      JSON.stringify(entry.allowedModels),
      entry.monthlyBudgetUsd,
      entry.rpmLimit,
      entry.tpmLimit,
      entry.createdAt,
      entry.lastUsedAt,
    );
    clientKeyIds.push(Number(result.lastInsertRowid));
  }

  const addUsage = db.prepare(`
    INSERT INTO usage_events(id, created_at, client_key_id, provider_id, model, requested_model, strategy, status, prompt_tokens, completion_tokens, cached_tokens, cost_usd, latency_ms, stream, estimated, fallback, error, session_id)
    VALUES (@id, @createdAt, @clientKeyId, @providerId, @model, @requestedModel, @strategy, @status, @promptTokens, @completionTokens, @cachedTokens, @costUsd, @latencyMs, @stream, @estimated, @fallback, @error, @sessionId)
  `);

  const now = Date.now();
  const comboNames = [...comboMeta.keys()];
  const events = [];

  for (let daysAgo = 59; daysAgo >= 0; daysAgo -= 1) {
    const date = new Date(now - daysAgo * DAY_MS);
    const weekend = date.getDay() === 0 || date.getDay() === 6;
    const ramp = (59 - daysAgo) / 59;
    const count = Math.round((72 + ramp * 30) * (weekend ? 0.6 : 1) + Math.random() * 12);

    for (let index = 0; index < count; index += 1) {
      const hour = 7 + Math.random() * 16;
      const minute = Math.random() * 60;
      let createdAt = new Date(
        date.getFullYear(),
        date.getMonth(),
        date.getDate(),
        Math.floor(hour),
        Math.floor(minute),
        Math.floor(Math.random() * 60),
      ).getTime();

      if (createdAt > now - 60 * 60 * 1000) {
        createdAt = now - (60 + Math.random() * 600) * 60 * 1000;
      }

      const clientKeyId =
        clientKeyIds[
          Math.random() < 0.58 ? 0 : Math.random() < 0.55 ? 1 : Math.random() < 0.5 ? 2 : 3
        ];

      const useCombo = Math.random() < 0.68;
      let requestedModel;
      let strategy = "";
      let provider;
      let modelId;

      if (useCombo) {
        requestedModel = pickWeighted(
          comboNames.map((name) => ({ name, weight: name === "smart" ? 4 : name === "fast" ? 5 : name === "cheap" ? 3 : 2 })),
          "weight",
        ).name;
        const meta = comboMeta.get(requestedModel);
        strategy = meta.strategy;
        const member = meta.members[Math.floor(Math.random() * meta.members.length)];
        provider = member.provider;
        modelId = member.id;
      } else {
        const picked = pickWeighted(usageModels);
        provider = picked.provider;
        modelId = picked.id;
        requestedModel = `${provider}/${modelId}`;
      }

      const roll = Math.random();
      const status = roll < 0.968 ? 200 : roll < 0.982 ? 429 : roll < 0.994 ? 500 : 404;
      const fallback = status === 200 && useCombo && Math.random() < 0.035 ? 1 : 0;

      events.push(
        makeEvent({
          createdAt,
          requestedModel,
          strategy,
          provider,
          modelId,
          clientKeyId,
          fallback,
          status,
          latencyMs: usageFor(provider, modelId).latency * (0.75 + Math.random() * 0.65),
        }),
      );
    }
  }

  events.sort((left, right) => left.createdAt - right.createdAt);

  const recent = [
    { requested: "smart", provider: "openai", id: "gpt-6.2-astra", latency: 3820, client: 0, fallback: 0 },
    { requested: "fast", provider: "groq", id: "openai/gpt-oss-20b", latency: 410, client: 0, fallback: 0 },
    { requested: "anthropic/claude-sonnet-5-5", provider: "anthropic", id: "claude-sonnet-5-5", latency: 1740, client: 1, fallback: 0 },
    { requested: "cheap", provider: "deepseek", id: "deepseek-flash", latency: 720, client: 0, fallback: 0 },
    { requested: "gemini/gemini-4-hydrogen", provider: "gemini", id: "gemini-4-hydrogen", latency: 1080, client: 2, fallback: 0 },
    { requested: "failover", provider: "openai", id: "gpt-6.2-sol", latency: 1980, client: 0, fallback: 1 },
    { requested: "smart", provider: "anthropic", id: "claude-opus-5-5", latency: 2510, client: 1, fallback: 0 },
    { requested: "fast", provider: "gemini", id: "gemini-3.8-flash", latency: 660, client: 0, fallback: 0 },
  ];

  recent.forEach((entry, index) => {
    const meta = comboMeta.get(entry.requested);
    events.push(
      makeEvent({
        createdAt: now - (1 + index * 2.6) * 60 * 1000,
        requestedModel: entry.requested,
        strategy: meta?.strategy ?? "",
        provider: entry.provider,
        modelId: entry.id,
        clientKeyId: clientKeyIds[entry.client],
        fallback: entry.fallback,
        latencyMs: entry.latency,
      }),
    );
  });

  for (const event of events) {
    addUsage.run(event);
  }

  const settings = db.prepare(
    "INSERT INTO settings(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
  );
  settings.run("password", hashSync(DEMO_PASSWORD, 10));
  settings.run("session_secret", randomBytes(32).toString("hex"));
  settings.run("gateway.usage_retention_days", "90");

  const totals = db
    .prepare("SELECT COUNT(*) AS requests, ROUND(SUM(cost_usd), 2) AS spend FROM usage_events")
    .get();

  const since = db
    .prepare("SELECT ROUND(SUM(cost_usd), 2) AS spend FROM usage_events WHERE created_at >= ?")
    .get(now - 7 * DAY_MS);

  return { totals, since };
});

const summary = insert();

db.close();

process.stdout.write(
  [
    `Seeded ${dbPath}`,
    `${providers.length} providers, ${providers.reduce((sum, p) => sum + p.models.length, 0)} models, ${combos.length} combos, ${clientKeys.length} client keys`,
    `${summary.totals.requests} requests, $${summary.totals.spend} total, $${summary.since.spend} in the last 7 days`,
    `Dashboard password: ${DEMO_PASSWORD}`,
    "",
  ].join("\n"),
);
