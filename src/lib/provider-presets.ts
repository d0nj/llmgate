export type PresetModel = {
  id: string;
  name: string;
  kind: "llm";
  contextWindow?: number;
  maxOutputTokens?: number;
  capabilities?: Array<string>;
  inputPrice?: number;
  outputPrice?: number;
  cachedInputPrice?: number;
};

export type ProviderCategory = "frontier" | "gateway" | "fast" | "open";

export type ProviderPreset = {
  id: string;
  label: string;
  baseUrl: string;
  format: "openai" | "claude" | "gemini";
  color: string;
  category: ProviderCategory;
  apiKeyUrl?: string;
  forceStream?: boolean;
  auth: { header: string; scheme: "bearer" | "raw" };
  headers?: Record<string, string>;
  models: Array<PresetModel>;
  transports?: Array<{
    format: "openai" | "claude" | "gemini";
    baseUrl: string;
    headers?: Record<string, string>;
    auth: { header: string; scheme: "bearer" | "raw" };
  }>;
};

const model = (
  id: string,
  name: string,
  contextWindow: number,
  maxOutputTokens: number,
  inputPrice: number,
  outputPrice: number,
  capabilities: Array<string>,
  cachedInputPrice: number,
): PresetModel => ({
  id,
  name,
  kind: "llm",
  contextWindow,
  maxOutputTokens,
  capabilities,
  inputPrice,
  outputPrice,
  cachedInputPrice,
});

export const providerPresets: Array<ProviderPreset> = [
  {
    id: "openai",
    label: "OpenAI",
    color: "#10A37F",
    category: "frontier",
    apiKeyUrl: "https://platform.openai.com/api-keys",
    baseUrl: "https://api.openai.com/v1/chat/completions",
    format: "openai",
    forceStream: true,
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("gpt-6.2-sol", "GPT-6.2 Sol", 1_050_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("gpt-6.1-terra", "GPT-6.1 Terra", 1_050_000, 128_000, 1, 5, ["tools","vision","reasoning"], 0.05),
      model("gpt-6-luna", "GPT-6 Luna", 1_050_000, 128_000, 0.1, 0.5, ["tools","vision","reasoning"], 0.01),
      model("gpt-6.2-astra", "GPT-6.2 Astra", 1_050_000, 128_000, 8, 40, ["tools","vision","reasoning"], 0.4),
    ],
  },
  {
    id: "anthropic",
    label: "Anthropic",
    color: "#D97757",
    category: "frontier",
    apiKeyUrl: "https://console.anthropic.com/settings/keys",
    baseUrl: "https://api.anthropic.com/v1/messages",
    format: "claude",
    auth: { header: "x-api-key", scheme: "raw" },
    headers: { "anthropic-version": "2023-06-01" },
    models: [
      model("claude-opus-5-5", "Claude Opus 5.5", 1_000_000, 128_000, 4, 20, ["tools","vision","reasoning"], 0.2),
      model("claude-sonnet-5-5", "Claude Sonnet 5.5", 1_000_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("claude-haiku-5-5", "Claude Haiku 5.5", 1_000_000, 128_000, 0.1, 0.5, ["tools","vision","reasoning"], 0.01),
      model("claude-fable-5-2", "Claude Fable 5.2", 1_000_000, 128_000, 8, 40, ["tools","vision","reasoning"], 0.2),
    ],
  },
  {
    id: "gemini",
    label: "Google Gemini",
    color: "#4285F4",
    category: "frontier",
    apiKeyUrl: "https://aistudio.google.com/app/apikey",
    baseUrl: "https://generativelanguage.googleapis.com/v1beta/models",
    format: "gemini",
    auth: { header: "x-goog-api-key", scheme: "raw" },
    models: [
      model("gemini-4-neon", "Gemini 4 Neon", 1_048_576, 65_536, 3, 15, ["tools","vision","reasoning"], 0.15),
      model("gemini-4-hydrogen", "Gemini 4 Hydrogen", 1_048_576, 65_536, 1.5, 7.5, ["tools","vision","reasoning"], 0.075),
      model("gemini-4-carbon", "Gemini 4 Carbon", 1_048_576, 32_768, 4, 20, ["tools","vision","reasoning"], 0.2),
      model("gemini-3.8-flash", "Gemini 3.8 Flash", 1_048_576, 65_536, 0.75, 3.75, ["tools","vision","reasoning"], 0.075),
    ],
  },
  {
    id: "openrouter",
    label: "OpenRouter",
    color: "#6467F2",
    category: "gateway",
    apiKeyUrl: "https://openrouter.ai/keys",
    baseUrl: "https://openrouter.ai/api/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    headers: { "HTTP-Referer": "https://llmgate.local", "X-Title": "llmgate" },
    models: [
      model("openai/gpt-6.2-sol", "GPT-6.2 Sol", 1_050_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("anthropic/claude-sonnet-5.5", "Claude Sonnet 5.5", 1_000_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("google/gemini-4-neon", "Gemini 4 Neon", 1_048_576, 65_536, 3, 15, ["tools","vision","reasoning"], 0.15),
      model("qwen/qwen4-max", "Qwen4 Max", 1_000_000, 131_072, 1.425, 4.275, ["tools","vision","reasoning"], 0.07125),
    ],
  },
  {
    id: "groq",
    label: "Groq",
    color: "#F55036",
    category: "fast",
    apiKeyUrl: "https://console.groq.com/keys",
    baseUrl: "https://api.groq.com/openai/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("qwen/qwen3.8-27b", "Qwen3.8 27B", 131_072, 16_384, 0.8, 4, ["tools","vision","reasoning"], 0.4),
      model("openai/gpt-oss-120b", "GPT OSS 120B", 131_072, 65_536, 0.33, 0.71, ["tools","reasoning"], 0.17),
      model("openai/gpt-oss-20b", "GPT OSS 20B", 131_072, 65_536, 0.17, 0.36, ["tools","reasoning"], 0.09),
    ],
  },
  {
    id: "deepseek",
    label: "DeepSeek",
    color: "#4D6BFE",
    category: "frontier",
    apiKeyUrl: "https://platform.deepseek.com/api_keys",
    baseUrl: "https://api.deepseek.com/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("deepseek-v4-pro", "DeepSeek V4 Pro", 1_048_576, 393_216, 0.66, 1.98, ["tools","reasoning"], 0.022),
      model("deepseek-flash", "DeepSeek V4.1 Flash 1017", 1_048_576, 393_216, 0.15, 0.6, ["tools","vision","reasoning"], 0.003),
    ],
    transports: [
      {
        format: "openai",
        baseUrl: "https://api.deepseek.com/chat/completions",
        auth: { header: "Authorization", scheme: "bearer" },
      },
      {
        format: "claude",
        baseUrl: "https://api.deepseek.com/anthropic/v1/messages",
        headers: { "anthropic-version": "2023-06-01" },
        auth: { header: "x-api-key", scheme: "raw" },
      },
    ],
  },
  {
    id: "nvidia",
    label: "NVIDIA NIM",
    color: "#76B900",
    category: "open",
    apiKeyUrl: "https://build.nvidia.com/settings/api-keys",
    baseUrl: "https://integrate.api.nvidia.com/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("nvidia/nemotron-3.5-super-vl-120b-a12b", "Nemotron 3.5 Super VL 120B", 1_048_576, 8192, 0, 0, ["tools","vision","reasoning"], 0),
      model("nvidia/nemotron-3-ultra-550b-a55b", "Nemotron 3 Ultra 550B", 1_000_000, 65_536, 0, 0, ["tools","reasoning"], 0),
      model("moonshotai/kimi-k3.1-pro", "Kimi K3.1 Pro", 1_048_576, 65_536, 0, 0, ["tools","vision","reasoning"], 0),
      model("minimaxai/minimax-m3.1-flash", "MiniMax M3.1 Flash", 262_144, 262_144, 0, 0, ["tools","vision","reasoning"], 0),
      model("mistralai/mistral-large-4-1t-a52b", "Mistral Large 4", 262_144, 262_144, 0, 0, ["tools","vision","reasoning"], 0),
      model("z-ai/glm-5.3-flash", "GLM-5.3 Flash", 1_000_000, 131_072, 0, 0, ["tools","vision","reasoning"], 0),
    ],
  },
  {
    id: "mistral",
    label: "Mistral",
    color: "#FF7000",
    category: "frontier",
    apiKeyUrl: "https://console.mistral.ai/api-keys",
    baseUrl: "https://api.mistral.ai/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("mistral-large-latest", "Mistral Large (latest)", 1_048_576, 262_144, 0.7, 2.1, ["tools","vision","reasoning"], 0.07),
      model("mistral-small-latest", "Mistral Small (latest)", 262_144, 256_000, 0.15, 0.6, ["tools","vision","reasoning"], 0.015),
      model("zai-glm-5-4", "GLM-5.4", 1_048_576, 128_000, 1.4, 4.4, ["tools","vision","reasoning"], 0.14),
    ],
  },
  {
    id: "xai",
    label: "xAI",
    color: "#111111",
    category: "frontier",
    apiKeyUrl: "https://console.x.ai",
    baseUrl: "https://api.x.ai/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("grok-4.7", "Grok 4.7", 500_000, 500_000, 2, 6, ["tools","vision","reasoning"], 0.5),
      model("grok-4.6", "Grok 4.6", 500_000, 500_000, 2, 6, ["tools","vision","reasoning"], 0.5),
      model("grok-4.3", "Grok 4.3", 1_000_000, 30_000, 1.25, 2.5, ["tools","vision","reasoning"], 0.2),
    ],
  },
  {
    id: "together",
    label: "Together",
    color: "#0F6FFF",
    category: "fast",
    apiKeyUrl: "https://api.together.ai/settings/api-keys",
    baseUrl: "https://api.together.xyz/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("stepfun-ai/Step-5", "Step 5", 1_048_576, 65_536, 1, 2.7, ["tools","vision","reasoning"], 0.1),
      model("Qwen/Qwen4-Max", "Qwen4 Max", 1_000_000, 262_144, 1.5, 4.5, ["tools","vision","reasoning"], 0.075),
      model("moonshotai/Kimi-K3.1-Pro", "Kimi K3.1 Pro", 1_048_576, 1_048_576, 2, 10, ["tools","vision","reasoning"], 0.2),
    ],
  },
  {
    id: "fireworks",
    label: "Fireworks",
    color: "#F54A00",
    category: "fast",
    apiKeyUrl: "https://fireworks.ai/account/api-keys",
    baseUrl: "https://api.fireworks.ai/inference/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("accounts/fireworks/models/qwen4-max", "Qwen4 Max", 262_144, 262_144, 1.5, 4.5, ["tools","vision","reasoning"], 0.075),
      model("accounts/fireworks/models/kimi-k3p1-pro", "Kimi K3.1 Pro", 1_048_576, 1_048_576, 2, 10, ["tools","vision","reasoning"], 0.2),
      model("accounts/fireworks/models/minimax-m3p1-flash", "MiniMax-M3.1-Flash", 1_048_576, 524_288, 0.15, 0.6, ["tools","vision","reasoning"], 0.015),
    ],
  },
  {
    id: "cerebras",
    label: "Cerebras",
    color: "#F26522",
    category: "fast",
    apiKeyUrl: "https://cloud.cerebras.ai",
    baseUrl: "https://api.cerebras.ai/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("qwen-3.8-27b", "Qwen3.8 27B", 131_072, 40_960, 0.99, 1.49, ["tools","vision","reasoning"], 0.99),
      model("gpt-oss-120b", "GPT OSS 120B", 131_072, 40_960, 0.35, 0.75, ["tools","reasoning"], 0.35),
    ],
  },
  {
    id: "glm",
    label: "Z.ai GLM (China)",
    color: "#2F5BFF",
    category: "open",
    apiKeyUrl: "https://bigmodel.cn/usercenter/proj-mgmt/apikeys",
    baseUrl: "https://open.bigmodel.cn/api/paas/v4/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("glm-5.4", "GLM-5.4", 1_000_000, 131_072, 1.19516, 4.18306, ["tools","vision","reasoning"], 0.29879),
      model("glm-5.3-flash", "GLM-5.3-Flash", 1_000_000, 131_072, 0.11952, 0.41831, ["tools","vision","reasoning"], 0.03436),
      model("glm-5.3-flashx", "GLM-5.3-FlashX", 1_000_000, 131_072, 0.29879, 1.04577, ["tools","vision","reasoning"], 0.08516),
    ],
  },
  {
    id: "glm-intl",
    label: "Z.ai GLM (International)",
    color: "#2F5BFF",
    category: "open",
    apiKeyUrl: "https://z.ai/manage-apikey/apikey-list",
    baseUrl: "https://api.z.ai/api/paas/v4/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("glm-5.4", "GLM-5.4", 1_000_000, 131_072, 1.19516, 4.18306, ["tools","vision","reasoning"], 0.29879),
      model("glm-5.3-flash", "GLM-5.3-Flash", 1_000_000, 131_072, 0.11952, 0.41831, ["tools","vision","reasoning"], 0.03436),
      model("glm-5.3-flashx", "GLM-5.3-FlashX", 1_000_000, 131_072, 0.29879, 1.04577, ["tools","vision","reasoning"], 0.08516),
    ],
  },
  {
    id: "minimax",
    label: "MiniMax",
    color: "#FF4E49",
    category: "open",
    apiKeyUrl: "https://platform.minimax.io/user-center/basic-information/interface-key",
    baseUrl: "https://api.minimax.io/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("MiniMax-M4", "MiniMax-M4", 1_000_000, 262_144, 0.8, 3.1, ["tools","vision","reasoning"], 0.05),
      model("MiniMax-M3.1-Flash", "MiniMax-M3.1-Flash", 1_000_000, 524_288, 0.15, 0.6, ["tools","vision","reasoning"], 0.015),
      model("MiniMax-M3", "MiniMax-M3", 1_000_000, 524_288, 0.3, 1.2, ["tools","vision","reasoning"], 0.06),
    ],
  },
  {
    id: "vercel-ai-gateway",
    label: "Vercel AI Gateway",
    color: "#000000",
    category: "gateway",
    apiKeyUrl: "https://vercel.com/dashboard/ai-gateway/api-keys",
    baseUrl: "https://ai-gateway.vercel.sh/v1/chat/completions",
    format: "openai",
    auth: { header: "Authorization", scheme: "bearer" },
    models: [
      model("openai/gpt-6.2-sol", "GPT-6.2 Sol", 1_050_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("anthropic/claude-sonnet-5.5", "Claude Sonnet 5.5", 1_000_000, 128_000, 2, 10, ["tools","vision","reasoning"], 0.1),
      model("google/gemini-4-neon", "Gemini 4 Neon", 1_000_000, 65_536, 3, 15, ["tools","vision","reasoning"], 0.15),
      model("mistral/mistral-large-4", "Mistral Large 4", 1_048_576, 262_144, 0.7, 2.1, ["tools","vision","reasoning"], 0.07),
    ],
  },
];

export function getProviderPreset(id: string): ProviderPreset | undefined {
  return providerPresets.find((preset) => preset.id === id);
}
