// Mirrors extensions/cli/vitest.global-dir-setup.ts: the extension-host suites
// import core sources directly, so a test that forgets to set TNT_GLOBAL_DIR
// would otherwise read and write the developer's real ~/.tnt. Give each worker
// a throwaway global directory, home and plugin cache instead.
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

const globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-test-"));
const homeDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-vscode-home-"));
const claudePluginsDir = fs.mkdtempSync(
  path.join(os.tmpdir(), "tnt-vscode-claude-plugins-"),
);

process.env.TNT_GLOBAL_DIR = globalDir;
process.env.HOME = homeDir;
process.env.USERPROFILE = homeDir;
process.env.TNT_CLAUDE_PLUGINS_DIR = claudePluginsDir;

process.on("exit", () => {
  try {
    fs.rmSync(globalDir, { recursive: true, force: true });
    fs.rmSync(homeDir, { recursive: true, force: true });
    fs.rmSync(claudePluginsDir, { recursive: true, force: true });
  } catch {
    // Ignore cleanup errors on exit.
  }
});
