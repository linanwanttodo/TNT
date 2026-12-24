import fs from "node:fs";
import path from "node:path";

import { BUNDLED_LSP_SERVERS } from "./bundledLspServers.js";
import { getPluginsDirectory } from "./directories.js";
import { loadKnownMarketplaces } from "./marketplaceRegistry.js";
import type {
  KnownMarketplace,
  MarketplaceManifest,
  MarketplacePluginEntry,
} from "./marketplaceTypes.js";

/**
 * The marketplace TNT brings with it. It is not a registry entry the user has
 * to add: its manifest and the plugins it carries are materialised under the
 * plugin directory on first use, so `/plugins` can list and install them the
 * same way as any catalogue's.
 */
export const BUILTIN_MARKETPLACE_NAME = "tnt";
export const BUNDLED_LSP_PLUGIN_NAME = "lsp";
export const BUNDLED_LSP_PLUGIN_VERSION = "1.0.0";

const BUNDLED_LSP_DESCRIPTION =
  "Language server presets for TypeScript/JavaScript, Python, Go, Rust, C/C++, Java and more. Servers start only when the binary is on PATH and the project has a matching root marker.";

function builtinMarketplaceRoot(): string {
  return path.join(
    getPluginsDirectory(),
    "marketplaces",
    BUILTIN_MARKETPLACE_NAME,
  );
}

function writeIfChanged(file: string, content: string): void {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  try {
    if (fs.readFileSync(file, "utf-8") === content) return;
  } catch {
    // Missing file: write it below.
  }
  fs.writeFileSync(file, content);
}

function marketplaceEntry(): MarketplacePluginEntry {
  return {
    name: BUNDLED_LSP_PLUGIN_NAME,
    source: `./plugins/${BUNDLED_LSP_PLUGIN_NAME}`,
    version: BUNDLED_LSP_PLUGIN_VERSION,
    displayName: "LSP Language Servers",
    description: BUNDLED_LSP_DESCRIPTION,
    category: "development",
    tags: ["lsp", "language-server", "typescript", "python", "go", "rust"],
    componentTypes: ["lspServers"],
    author: { name: "TNT" },
  };
}

/**
 * Write the bundled marketplace and the lsp plugin tree to disk (only when
 * their content changed) and return the registry-shaped record.
 */
export function getBuiltinMarketplaceRecord(): KnownMarketplace {
  const root = builtinMarketplaceRoot();
  const manifestPath = path.join(root, ".claude-plugin", "marketplace.json");
  const manifest: MarketplaceManifest = {
    name: BUILTIN_MARKETPLACE_NAME,
    owner: { name: "TNT" },
    metadata: { description: "Plugins bundled with TNT" },
    plugins: [marketplaceEntry()],
  };
  writeIfChanged(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);

  const pluginRoot = path.join(root, "plugins", BUNDLED_LSP_PLUGIN_NAME);
  const pluginManifest = path.join(pluginRoot, ".claude-plugin", "plugin.json");
  writeIfChanged(
    pluginManifest,
    `${JSON.stringify(
      {
        name: BUNDLED_LSP_PLUGIN_NAME,
        version: BUNDLED_LSP_PLUGIN_VERSION,
        description: BUNDLED_LSP_DESCRIPTION,
        lspServers: "./lsp.json",
      },
      null,
      2,
    )}\n`,
  );
  writeIfChanged(
    path.join(pluginRoot, "lsp.json"),
    `${JSON.stringify(BUNDLED_LSP_SERVERS, null, 2)}\n`,
  );

  return {
    source: { source: "directory", path: root },
    installLocation: manifestPath,
    lastUpdated: "built-in",
  };
}

/** The bundled catalogue as the plugin browser and search consume it. */
export function getBuiltinMarketplaceCatalog(): {
  marketplace: string;
  plugins: MarketplacePluginEntry[];
} {
  return {
    marketplace: BUILTIN_MARKETPLACE_NAME,
    plugins: [marketplaceEntry()],
  };
}

/** One marketplace record, falling back to the bundled one by name. */
export function getMarketplaceRecord(
  name: string,
): KnownMarketplace | undefined {
  const known = loadKnownMarketplaces()[name];
  if (known) return known;
  if (name === BUILTIN_MARKETPLACE_NAME) return getBuiltinMarketplaceRecord();
  return undefined;
}
