/**
 * @file Generate config.yaml file from template. Also intended to run as a child process.
 *
 * tnt has no JetBrains product: the config schemas are generated and copied
 * for the VS Code extension only, so there is no intellij webview to write
 * into and no IPC channel (the parent calls the functions directly).
 */

const fs = require("fs");
const path = require("path");

const { execCmdSync } = require("../../../scripts/util");

const { tntDir } = require("./utils");

async function generateConfigYamlSchema() {
  process.chdir(path.join(tntDir, "packages", "config-yaml"));
  execCmdSync("npm install");
  execCmdSync("npm run build");
  execCmdSync("npm run generate-schema");
  fs.copyFileSync(
    path.join("schema", "config-yaml-schema.json"),
    path.join(tntDir, "extensions", "vscode", "config-yaml-schema.json"),
  );
  console.log("[info] Generated config.yaml schema");
}

async function copyConfigSchema() {
  process.chdir(path.join(tntDir, "extensions", "vscode"));
  // Modify and copy for .tntc.json
  const schema = JSON.parse(fs.readFileSync("config_schema.json", "utf8"));
  schema.$defs.SerializedContinueConfig.properties.mergeBehavior = {
    type: "string",
    enum: ["merge", "overwrite"],
    default: "merge",
    title: "Merge behavior",
    markdownDescription:
      "If set to 'merge', .tntc.json will be applied on top of config.json (arrays and objects are merged). If set to 'overwrite', then every top-level property of .tntc.json will overwrite that property from config.json.",
    "x-vscode-markdown-description":
      "<p>If set to <code>merge</code>, <code>.tntc.json</code> will be applied on top of <code>config.json</code> (arrays and objects are merged). If set to <code>overwrite</code>, then every top-level property of <code>.tntc.json</code> will overwrite that property from <code>config.json</code>.</p>",
  };
  fs.writeFileSync("tnt_rc_schema.json", JSON.stringify(schema, null, 2));
  console.log("[info] Copied config schema for the VS Code extension");
}

async function generateAndCopyConfigYamlSchema() {
  await generateConfigYamlSchema();
  await copyConfigSchema();
}

module.exports = {
  generateAndCopyConfigYamlSchema,
  generateConfigYamlSchema,
  copyConfigSchema,
};
