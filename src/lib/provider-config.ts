import { z } from "zod";

const providerConfigModelSchema = z.object({
  id: z.string(),
  name: z.string().optional(),
  kind: z.string().optional(),
  upstreamId: z.string().optional(),
  targetFormat: z.string().optional(),
  contextWindow: z.number().optional(),
  maxOutputTokens: z.number().optional(),
  capabilities: z.array(z.string()).optional(),
  inputPrice: z.number().optional(),
  outputPrice: z.number().optional(),
  cachedInputPrice: z.number().optional(),
  intelligenceIndex: z.number().optional(),
  speed: z.number().optional(),
  manualOverride: z.boolean().optional(),
});

const providerConfigSchema = z.object({
  id: z.string().optional(),
  alias: z.string().optional(),
  displayName: z.string().optional(),
  baseUrl: z.string().optional(),
  format: z.string().optional(),
  models: z.array(providerConfigModelSchema).optional(),
});

export type ProviderConfigModel = z.infer<typeof providerConfigModelSchema>;

export type ProviderConfig = z.infer<typeof providerConfigSchema>;

export function parseProviderConfig(value: string): ProviderConfig {
  try {
    const parsed = providerConfigSchema.safeParse(JSON.parse(value));

    return parsed.success ? parsed.data : {};
  } catch {
    return {};
  }
}
