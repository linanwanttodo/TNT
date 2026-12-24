import { DEFAULTS } from "./defaults.mjs";
import { readEnv } from "./env.mjs";

export function loadConfig(fileConfig = {}, env = process.env) {
  return { ...DEFAULTS, ...fileConfig, ...readEnv(env) };
}
