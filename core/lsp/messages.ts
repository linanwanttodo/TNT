/**
 * Guidance shown when a language feature finds no server. TNT ships no server
 * itself; the bundled plugin declares the common presets and the same plugin
 * mechanism accepts a user's own declarations.
 */
export const NO_LANGUAGE_SERVER_GUIDANCE =
  "No language server is configured. Install the bundled LSP plugin with /plugins install lsp@tnt --yes, or declare a server under lspServers in a plugin manifest.";
