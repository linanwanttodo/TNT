// Stages the bundled TNT agent archive that ships inside the vsix as
// `agent/tnt-cli.tar.gz`. The archive is the canonical CLI release tarball:
// either supplied through TNT_BUNDLED_AGENT_TARBALL (already built), or built
// here by extensions/cli/scripts/package-release.sh for the target platform.

const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");

function stageBundledAgent({ extensionDir, target }) {
  const outDir = path.join(extensionDir, "agent");
  const outFile = path.join(outDir, "tnt-cli.tar.gz");
  const supplied = process.env.TNT_BUNDLED_AGENT_TARBALL;
  let source;
  if (supplied) {
    source = path.resolve(supplied);
    if (!fs.existsSync(source)) {
      throw new Error(
        `TNT_BUNDLED_AGENT_TARBALL points at a missing file: ${source}`,
      );
    }
    console.log(`[info] Using prebuilt bundled agent archive ${source}`);
  } else {
    const cliDir = path.resolve(extensionDir, "..", "cli");
    const version = JSON.parse(
      fs.readFileSync(path.join(cliDir, "package.json"), "utf8"),
    ).version;
    console.log(`[info] Building the bundled TNT agent for ${target}`);
    execFileSync("bash", [path.join(cliDir, "scripts", "package-release.sh")], {
      cwd: cliDir,
      env: { ...process.env, TNT_PLATFORM: target },
      stdio: "inherit",
    });
    source = path.join(cliDir, `tnt-cli-v${version}-${target}.tar.gz`);
    if (!fs.existsSync(source)) {
      throw new Error(
        `package-release.sh did not produce ${source}; cannot bundle the TNT agent.`,
      );
    }
  }
  fs.mkdirSync(outDir, { recursive: true });
  fs.copyFileSync(source, outFile);
  const sizeMb = (fs.statSync(outFile).size / (1024 * 1024)).toFixed(1);
  console.log(`[info] Bundled TNT agent staged at ${outFile} (${sizeMb} MB)`);
  return outFile;
}

module.exports = { stageBundledAgent };
