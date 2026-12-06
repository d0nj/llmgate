import { z } from "zod";

export const comboConfigSchema = z.object({
  minQuality: z.number().optional(),
  maxBlendedPrice: z.number().optional(),
  minContextWindow: z.number().optional(),
  capabilities: z.array(z.string()).optional(),
  sortBy: z.string().optional(),
  sortDesc: z.boolean().optional(),
});

export type ComboConfig = z.infer<typeof comboConfigSchema>;
