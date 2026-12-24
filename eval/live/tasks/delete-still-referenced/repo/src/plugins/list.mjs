export function listConfiguredPlugins(plugins = []) {
  return plugins.map((plugin) => plugin.toUpperCase());
}
