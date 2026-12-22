/**
 * Guard against stale build artifacts ("老代码带入").
 *
 * The CLI bundler aliases @tnt/* to each package's dist/index.js, so a
 * dist older than its src silently ships old code. This
 * script walks those packages, compares newest src mtime against newest dist
 * mtime, and rebuilds anything stale (or missing) BEFORE the CLI build runs.
 * It is wired as a prebuild/pretypecheck hook so a plain `npm run build`
 * can never bundle yesterday's artifacts.
 *
 * Invoked through `node`, never as a binary: a shebang line breaks the module
 * when a test imports it and Windows checks the file out with CRLF endings.
 */
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = fileURLToPath(new URL(".", import.meta.url));
const REPO = resolve(HERE, "../../..");

// Packages whose dist is consumed by the CLI bundler or by TS project refs.
// Every entry must have a "build" script in its own package.json.
const TARGETS = [
  { name: "config-types", dir: "packages/config-types" },
  { name: "fetch", dir: "packages/fetch" },
  { name: "llm-info", dir: "packages/llm-info" },
  { name: "terminal-security", dir: "packages/terminal-security" },
  { name: "config-yaml", dir: "packages/config-yaml" },
  { name: "openai-adapters", dir: "packages/openai-adapters" },
  // core has no src/ directory: its sources sit directly under the package
  // root, so its newest source is computed over *.ts files there instead.
  { name: "core", dir: "core", packageRootSources: true },
  {
    name: "@tnt/sdk",
    dir: "packages/sdk/typescript",
    extraInstalls: ["packages/sdk/typescript/api"],
  },
];

/** Newest mtime of files under dir (recursive, skipping node_modules). */
function newestMtime(dir, skipNodeModules = true) {
  let newest = 0;
  const walk = (current) => {
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        if (skipNodeModules && entry.name === "node_modules") continue;
        walk(join(current, entry.name));
      } else {
        const mtime = statSync(join(current, entry.name)).mtimeMs;
        if (mtime > newest) newest = mtime;
      }
    }
  };
  if (!existsSync(dir)) return newest;
  walk(dir);
  return newest;
}

// Generated output inside a package root must never count as a source
// timestamp: newer dist/ or coverage/ files would mask a stale build.
const GENERATED_DIRS = new Set(["node_modules", "dist", "coverage"]);

function isTsFile(name) {
  return name.endsWith(".ts");
}

/** Newest mtime of *.ts files under dir (recursive), or 0 when none exist. */
export function newestTsMtime(dir) {
  let newest = 0;
  const walk = (current) => {
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const full = join(current, entry.name);
      if (entry.isDirectory()) {
        if (GENERATED_DIRS.has(entry.name)) continue;
        walk(full);
      } else if (isTsFile(entry.name)) {
        const mtime = statSync(full).mtimeMs;
        if (mtime > newest) newest = mtime;
      }
    }
  };
  if (!existsSync(dir)) return newest;
  walk(dir);
  return newest;
}

/**
 * Newest mtime of a target's source files. Packages keep their sources under
 * src/; a target with packageRootSources keeps them directly under the
 * package root, so it is measured over its *.ts files instead.
 */
export function newestSourceMtime(pkgDir, target) {
  if (target.packageRootSources) return newestTsMtime(pkgDir);
  return newestMtime(join(pkgDir, "src"));
}

function main() {
  const rebuilt = [];
  const failures = [];

  for (const target of TARGETS) {
    const pkgDir = resolve(REPO, target.dir);
    const pkgJsonPath = join(pkgDir, "package.json");
    if (!existsSync(pkgJsonPath)) {
      failures.push(`${target.name}: package.json not found at ${pkgDir}`);
      continue;
    }
    const pkg = JSON.parse(readFileSync(pkgJsonPath, "utf-8"));
    if (!pkg.scripts?.build) {
      // No build script → nothing to refresh; report loudly instead of silently skipping.
      failures.push(`${target.name}: no "build" script in package.json`);
      continue;
    }

    // Bootstrap each dependency package's node_modules BEFORE the staleness
    // check, for two independent reasons: their own build needs typescript
    // and @types/node from there, and the CLI bundle resolves the imports of
    // their sources (zod, winston, dotenv, ...) from their node_modules — a
    // "fresh" artifact without installed deps still breaks the bundle.
    if (!existsSync(join(pkgDir, "node_modules"))) {
      console.log(
        `[ensure-fresh-deps] bootstrapping ${target.name} (npm install) ...`,
      );
      const installed = spawnSync(
        "npm",
        [
          "install",
          "--no-audit",
          "--no-fund",
          "--loglevel=error",
          "--prefix",
          pkgDir,
        ],
        { stdio: "inherit", shell: false },
      );
      if (installed.status !== 0) {
        failures.push(
          `${target.name}: npm install failed (exit ${installed.status})`,
        );
        continue;
      }
    }

    // Sibling packages (the SDK's api/ subtree) must also be installed before
    // the staleness check: the sdk's declarations import api's, so a build
    // with an uninstalled api sibling emits broken declarations and every
    // consumer of those types degrades to implicit any.
    for (const extra of target.extraInstalls ?? []) {
      const extraDir = resolve(REPO, extra);
      if (existsSync(join(extraDir, "node_modules"))) continue;
      console.log(
        `[ensure-fresh-deps] bootstrapping ${target.name} sibling (${extra}) ...`,
      );
      spawnSync(
        "npm",
        [
          "install",
          "--no-audit",
          "--no-fund",
          "--loglevel=error",
          "--prefix",
          extraDir,
        ],
        { stdio: "inherit", shell: false },
      );
    }

    const srcNewest = newestSourceMtime(pkgDir, target);
    const distNewest = newestMtime(join(pkgDir, "dist"));
    const stale = distNewest === 0 || (srcNewest > 0 && srcNewest > distNewest);
    if (!stale) continue;

    console.log(`[ensure-fresh-deps] rebuilding stale ${target.name} ...`);
    const result = spawnSync("npm", ["run", "build", "--prefix", pkgDir], {
      stdio: "inherit",
      shell: false,
    });
    if (result.status !== 0) {
      failures.push(`${target.name}: rebuild failed (exit ${result.status})`);
    } else {
      rebuilt.push(target.name);
    }
  }

  if (rebuilt.length > 0) {
    console.log(`[ensure-fresh-deps] refreshed: ${rebuilt.join(", ")}`);
  } else {
    console.log("[ensure-fresh-deps] all artifacts are up to date");
  }
  if (failures.length > 0) {
    for (const failure of failures) {
      console.error(`[ensure-fresh-deps] ${failure}`);
    }
    process.exit(1);
  }
}

// Run only when executed directly; importing the module (for tests) must not
// trigger rebuilds.
if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  main();
}
