import { eq } from "drizzle-orm";
import { getDb } from "@/src/db";
import type { Db } from "@/src/db";
import { providerConfigs, providerKeys, providers } from "@/src/db/schema";
import { parseProviderConfig } from "./provider-config";
import type { ProviderConfig, ProviderConfigModel } from "./provider-config";
import { getProviderPreset, providerPresets } from "./provider-presets";
import type { ProviderCategory, ProviderPreset } from "./provider-presets";

export type ProviderStatus = "not-connected" | "no-keys" | "cooling" | "ready";

export type ProviderKeyView = {
  id: number;
  cooldownUntil: number;
  backoffLevel: number;
  cooling: boolean;
};

export type ProviderView = {
  id: string;
  name: string;
  color: string;
  category: ProviderCategory;
  format: string;
  baseUrl: string;
  connected: boolean;
  keys: Array<ProviderKeyView>;
  keyCount: number;
  cooling: boolean;
  status: ProviderStatus;
  models: Array<ProviderConfigModel>;
  modelCount: number;
  readOnly: boolean;
};

const DEFAULT_COLOR = "#0A7A52";
const DEFAULT_CATEGORY: ProviderCategory = "gateway";

type ProviderKeyRow = Omit<ProviderKeyView, "cooling"> & { providerId: string };

function keyViewsByProvider(rows: Array<ProviderKeyRow>): Map<string, Array<ProviderKeyView>> {
  const grouped = new Map<string, Array<ProviderKeyView>>();

  for (const row of rows) {
    const keys = grouped.get(row.providerId) ?? [];
    keys.push({
      id: row.id,
      cooldownUntil: row.cooldownUntil,
      backoffLevel: row.backoffLevel,
      cooling: false,
    });
    grouped.set(row.providerId, keys);
  }

  return grouped;
}

function buildProviderView(
  id: string,
  config: ProviderConfig | null,
  keys: Array<ProviderKeyView>,
  now: number,
  preset?: ProviderPreset,
): ProviderView {
  const connected = config !== null;
  const models = config ? (config.models ?? []) : (preset?.models ?? []);
  const cooling = keys.some((key) => key.cooldownUntil > now);
  const keyViews = keys.map((key) => ({ ...key, cooling: key.cooldownUntil > now }));

  const status: ProviderStatus = !connected
    ? "not-connected"
    : keys.length === 0
      ? "no-keys"
      : cooling
        ? "cooling"
        : "ready";

  return {
    id,
    name: config?.displayName || config?.alias || preset?.label || id,
    color: preset?.color ?? DEFAULT_COLOR,
    category: preset?.category ?? DEFAULT_CATEGORY,
    format: config?.format || preset?.format || "openai",
    baseUrl: config?.baseUrl || preset?.baseUrl || "",
    connected,
    keys: keyViews,
    keyCount: keys.length,
    cooling,
    status,
    models,
    modelCount: models.length,
    readOnly: !connected,
  };
}

export async function createProviderViews(db: Db, now: Date = new Date()): Promise<Array<ProviderView>> {
  const [configRows, providerRows, keyRows] = await Promise.all([
    db
      .select({ providerId: providerConfigs.providerId, config: providerConfigs.config })
      .from(providerConfigs)
      .orderBy(providerConfigs.providerId),
    db.select({ id: providers.id }).from(providers).orderBy(providers.id),
    db
      .select({
        id: providerKeys.id,
        providerId: providerKeys.providerId,
        cooldownUntil: providerKeys.cooldownUntil,
        backoffLevel: providerKeys.backoffLevel,
      })
      .from(providerKeys)
      .orderBy(providerKeys.id),
  ]);

  const configs = new Map(configRows.map((row) => [row.providerId, parseProviderConfig(row.config)]));

  const connectedIds = new Set([
    ...providerRows.map((row) => row.id),
    ...configRows.map((row) => row.providerId),
  ]);

  const keysByProvider = keyViewsByProvider(keyRows);
  const nowMs = now.getTime();
  const presetIds = new Set(providerPresets.map((preset) => preset.id));

  const views = providerPresets.map((preset) =>
    buildProviderView(
      preset.id,
      connectedIds.has(preset.id) ? (configs.get(preset.id) ?? {}) : null,
      keysByProvider.get(preset.id) ?? [],
      nowMs,
      preset,
    ),
  );

  const customIds = [...connectedIds].filter((id) => !presetIds.has(id)).sort();

  for (const id of customIds) {
    views.push(
      buildProviderView(id, configs.get(id) ?? {}, keysByProvider.get(id) ?? [], nowMs),
    );
  }

  return views;
}

export async function createProviderView(
  db: Db,
  id: string,
  now: Date = new Date(),
): Promise<ProviderView | null> {
  const [[configRow], [providerRow]] = await Promise.all([
    db
      .select({ config: providerConfigs.config })
      .from(providerConfigs)
      .where(eq(providerConfigs.providerId, id)),
    db.select({ id: providers.id }).from(providers).where(eq(providers.id, id)),
  ]);

  const preset = getProviderPreset(id);

  if (!configRow && !providerRow && !preset) {
    return null;
  }

  const keyRows = await db
    .select({
      id: providerKeys.id,
      providerId: providerKeys.providerId,
      cooldownUntil: providerKeys.cooldownUntil,
      backoffLevel: providerKeys.backoffLevel,
    })
    .from(providerKeys)
    .where(eq(providerKeys.providerId, id))
    .orderBy(providerKeys.id);

  const config = configRow ? parseProviderConfig(configRow.config) : providerRow ? {} : null;
  const keys = keyViewsByProvider(keyRows).get(id) ?? [];

  return buildProviderView(id, config, keys, now.getTime(), preset);
}

export async function listProviderViews(): Promise<Array<ProviderView>> {
  return createProviderViews(getDb());
}

export async function getProviderView(id: string): Promise<ProviderView | null> {
  return createProviderView(getDb(), id);
}
