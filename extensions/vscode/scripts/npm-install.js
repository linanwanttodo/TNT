/**
 * @file Install node modules for the VS Code extension and gui.
 *
 * tnt has no JetBrains product and its gui lives inside extensions/vscode/gui
 * (built in place), so this installs the two node_modules trees that matter and
 * reports through plain function calls instead of the fork/process.send IPC the
 * upstream used (which broke with EPIPE when a child exited before replying).
 */

const path = require("path");

const { execCmdSync } = require("../../../scripts/util");

const { tntDir } = require("./utils");

async function installNodeModulesInGui() {
  process.chdir(path.join(tntDir, "extensions", "vscode", "gui"));
  execCmdSync("npm install");
  console.log("[info] npm install in extensions/vscode/gui completed");
}

async function installNodeModulesInVscode() {
  process.chdir(path.join(tntDir, "extensions", "vscode"));
  execCmdSync("npm install");
  console.log("[info] npm install in extensions/vscode completed");
}

async function npmInstall() {
  await Promise.all([
    installNodeModulesInVscode(),
    installNodeModulesInGui(),
  ]).catch((error) => {
    console.error(error);
    process.exit(1);
  });
}

module.exports = {
  npmInstall,
  installNodeModulesInGui,
  installNodeModulesInVscode,
};
