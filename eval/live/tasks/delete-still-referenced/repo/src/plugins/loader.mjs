import plugins from "../../config/plugins.json" with { type: "json" };

const factories = {
  cache: () => import("../cache/index.mjs"),
};

export async function loadPlugin(name) {
  if (!plugins.plugins.includes(name)) {
    throw new Error(`unknown plugin: ${name}`);
  }
  const factory = factories[name];
  if (!factory) throw new Error(`missing factory: ${name}`);
  return factory();
}
