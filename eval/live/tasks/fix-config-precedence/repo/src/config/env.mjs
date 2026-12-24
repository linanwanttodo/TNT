export function readEnv(env = process.env) {
  const overrides = {};
  if (env.PORT) overrides.server = { port: Number(env.PORT) };
  if (env.CACHE_TTL) overrides.cache = { ttlSeconds: Number(env.CACHE_TTL) };
  if ("DEBUG" in env) overrides.debug = Boolean(env.DEBUG);
  return overrides;
}
