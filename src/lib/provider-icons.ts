export type ProviderIcon = {
  src: string;
  tint?: string;
};

const icons = {
  openai: { src: "/providers/openai.svg", tint: "#10A37F" },
  anthropic: { src: "/providers/anthropic.svg", tint: "#D97757" },
  gemini: { src: "/providers/gemini.svg" },
  openrouter: { src: "/providers/openrouter.svg", tint: "#6467F2" },
  groq: { src: "/providers/groq.svg", tint: "#F55036" },
  deepseek: { src: "/providers/deepseek.svg" },
  mistral: { src: "/providers/mistral.svg" },
  xai: { src: "/providers/xai.svg", tint: "var(--foreground)" },
  together: { src: "/providers/together.svg" },
  fireworks: { src: "/providers/fireworks.svg" },
  cerebras: { src: "/providers/cerebras.svg" },
  glm: { src: "/providers/glm.svg" },
  "glm-intl": { src: "/providers/glm.svg" },
  minimax: { src: "/providers/minimax.svg" },
  nvidia: { src: "/providers/nvidia.svg", tint: "#76B900" },
  "vercel-ai-gateway": { src: "/providers/vercel-ai-gateway.svg", tint: "var(--foreground)" },
} satisfies Record<string, ProviderIcon>;

export const providerIcons = new Map<string, ProviderIcon>(Object.entries(icons));
