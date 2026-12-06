import { resolve } from "node:path";

export const databasePath = process.env.GATEWAY_DB
  ? resolve(process.env.GATEWAY_DB)
  : resolve("data", "llmgate.db");
