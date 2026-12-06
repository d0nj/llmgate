import { resolve } from "node:path";
import { migrate } from "drizzle-orm/better-sqlite3/migrator";
import { describe, expect, it } from "vitest";
import { createDb } from "@/src/db";
import type { Db } from "@/src/db";
import { providerConfigs, providerKeys, providers } from "@/src/db/schema";
import { getProviderPreset } from "@/src/lib/provider-presets";
import type { ProviderConfig } from "@/src/lib/provider-config";
import { createProviderView, createProviderViews } from "@/src/lib/provider-view";

const NOW = new Date(2026, 10, 5, 12, 0, 0);
const MINUTE_MS = 60 * 1000;

function setup(): Db {
  const db = createDb(":memory:");
  migrate(db, { migrationsFolder: resolve("drizzle") });

  return db;
}

let keySequence = 0;

function connect(
  db: Db,
  id: string,
  config: ProviderConfig,
  keys: Array<{ cooldownUntil?: number; backoffLevel?: number }> = [],
) {
  db.insert(providers).values({ id }).run();
  db.insert(providerConfigs)
    .values({ providerId: id, config: JSON.stringify({ id, ...config }) })
    .run();

  for (const key of keys) {
    keySequence += 1;
    db.insert(providerKeys)
      .values({
        providerId: id,
        key: `sk-test-${keySequence}`,
        cooldownUntil: key.cooldownUntil ?? 0,
        backoffLevel: key.backoffLevel ?? 0,
      })
      .run();
  }
}

async function view(db: Db, id: string) {
  const result = await createProviderView(db, id, NOW);

  if (!result) {throw new Error(`missing provider view ${id}`);}

  return result;
}

describe("createProviderViews", () => {
  it("shows an unconnected preset with read-only preset models", async () => {
    const db = setup();
    const preset = getProviderPreset("openai");

    if (!preset) {throw new Error("missing openai preset");}

    const result = await createProviderView(db, "openai", NOW);

    expect(result).toMatchObject({
      id: "openai",
      name: "OpenAI",
      color: preset.color,
      category: preset.category,
      format: preset.format,
      baseUrl: preset.baseUrl,
      connected: false,
      keyCount: 0,
      cooling: false,
      status: "not-connected",
      modelCount: preset.models.length,
      readOnly: true,
    });
    expect(result?.models).toEqual(preset.models);
  });

  it("prefers displayName over alias for connected providers", async () => {
    const db = setup();
    connect(db, "openai", { alias: "openai", displayName: "Acme OpenAI", models: [] });

    const result = await view(db, "openai");

    expect(result.name).toBe("Acme OpenAI");
    expect(result.connected).toBe(true);
    expect(result.readOnly).toBe(false);
  });

  it("does not fall back to preset models when a connected config has none", async () => {
    const db = setup();
    connect(db, "anthropic", { alias: "anthropic", displayName: "Anthropic", models: [] });

    const result = await view(db, "anthropic");

    expect(result.models).toEqual([]);
    expect(result.modelCount).toBe(0);
    expect(result.readOnly).toBe(false);
  });

  it("reports no-keys, cooling and ready states", async () => {
    const db = setup();
    connect(db, "openai", { alias: "openai", models: [] });
    connect(db, "anthropic", { alias: "anthropic", models: [] }, [{ cooldownUntil: 0 }]);
    connect(db, "groq", { alias: "groq", models: [] }, [{ cooldownUntil: NOW.getTime() + MINUTE_MS }]);

    await expect(view(db, "openai")).resolves.toMatchObject({
      status: "no-keys",
      cooling: false,
      keyCount: 0,
    });
    await expect(view(db, "anthropic")).resolves.toMatchObject({
      status: "ready",
      cooling: false,
      keyCount: 1,
    });
    await expect(view(db, "groq")).resolves.toMatchObject({
      status: "cooling",
      cooling: true,
      keyCount: 1,
    });
  });

  it("assigns gateway category and default color to custom providers", async () => {
    const db = setup();
    connect(db, "acme", {
      alias: "acme",
      displayName: "Acme AI",
      baseUrl: "https://api.acme.test/v1/chat/completions",
      format: "openai",
      models: [{ id: "acme-1", name: "Acme 1", kind: "llm" }],
    });

    const result = await view(db, "acme");

    expect(result).toMatchObject({
      id: "acme",
      name: "Acme AI",
      category: "gateway",
      color: "#0A7A52",
      format: "openai",
      baseUrl: "https://api.acme.test/v1/chat/completions",
      connected: true,
      readOnly: false,
      modelCount: 1,
    });
  });

  it("counts keys and models for list and detail views", async () => {
    const db = setup();
    connect(
      db,
      "deepseek",
      {
        alias: "deepseek",
        displayName: "DeepSeek",
        models: [
          { id: "deepseek-v4-pro", name: "DeepSeek V4 Pro", kind: "llm" },
          { id: "deepseek-flash", name: "DeepSeek Flash", kind: "llm" },
        ],
      },
      [{ cooldownUntil: 0 }, { cooldownUntil: NOW.getTime() + MINUTE_MS, backoffLevel: 2 }],
    );

    const detail = await view(db, "deepseek");
    const list = await createProviderViews(db, NOW);
    const listed = list.find((provider) => provider.id === "deepseek");

    expect(detail.keyCount).toBe(2);
    expect(detail.modelCount).toBe(2);
    expect(detail.keys).toHaveLength(2);
    expect(detail.keys[1].backoffLevel).toBe(2);
    expect(detail.cooling).toBe(true);
    expect(listed).toMatchObject({ keyCount: 2, modelCount: 2, cooling: true, status: "cooling" });
  });

  it("returns null for an unknown provider", async () => {
    const db = setup();
    await expect(createProviderView(db, "missing", NOW)).resolves.toBeNull();
  });
});
