import fs from "fs";
import os from "os";
import path from "path";

import { t } from "core/i18n/index.js";
import { getMarketplacesDirectory } from "core/plugins/directories.js";
import { safeExtractTarball } from "core/util/safeTarball.js";

import {
  KnownMarketplace,
  MarketplaceSource,
  isSameSource,
  sanitizeSegment,
} from "./marketplaceTypes.js";

export interface CommandResult {
  code: number;
  stdout: string;
  stderr: string;
}

export type CommandRunner = (
  file: string,
  args: string[],
  options: { cwd?: string; env?: Record<string, string> },
) => Promise<CommandResult>;

export type FetchJson = (
  url: string,
  headers: Record<string, string>,
) => Promise<unknown>;

export interface MarketplaceDeps {
  run: CommandRunner;
  fetchJson: FetchJson;
  fetchArchive?: (url: string, init: RequestInit) => Promise<Response>;
  gitAvailable: () => boolean;
  sshConfiguredForGitHub: () => Promise<boolean>;
}

export interface ResolvedMarketplace {
  /** Absolute path of the marketplace manifest on disk. */
  manifestPath: string;
  /** Directory the registry may clean up for this marketplace. */
  cacheDir: string;
  /** True when an existing checkout was reused instead of re-fetched. */
  reused: boolean;
}

export class MarketplaceFetchError extends Error {}

/**
 * No interactive credential prompts, and no silently trusting a host key: a
 * marketplace fetch runs in the background, so a prompt would hang the session
 * and an auto-accepted key would be a credential leak on a name we did not
 * choose.
 */
export const GIT_NO_PROMPT_ENV: Record<string, string> = {
  GIT_TERMINAL_PROMPT: "0",
  GIT_SSH_COMMAND:
    "ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=yes",
};

const MANIFEST_RELPATH = path.join(".claude-plugin", "marketplace.json");

/** A manifest supplies this ref and it reaches git argv: keep it a ref, not a flag. */
const SAFE_GIT_REF = /^[A-Za-z0-9][A-Za-z0-9._/-]*$/;

export function isSafeGitRef(ref: string): boolean {
  return SAFE_GIT_REF.test(ref) && !ref.includes("..") && !ref.startsWith("-");
}

const GITHUB_REPO = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

function outside(base: string, target: string): boolean {
  const rel = path.relative(base, target);
  return (
    rel !== "" &&
    (rel === ".." || rel.startsWith(".." + path.sep) || path.isAbsolute(rel))
  );
}

function escapeError(relative: string): MarketplaceFetchError {
  return new MarketplaceFetchError(
    t("plugins.couldNotFetch", {
      reason: `path escapes the checkout: ${relative}`,
    }),
  );
}

/**
 * The real path of the deepest ancestor of `target` that exists, or null when
 * nothing up to the filesystem root can be resolved.
 */
function nearestRealPath(target: string): string | null {
  let current = target;
  for (;;) {
    try {
      return fs.realpathSync(current);
    } catch {
      const parent = path.dirname(current);
      if (parent === current) return null;
      current = parent;
    }
  }
}

/**
 * Join a manifest-supplied path under `base`, refusing anything that escapes.
 *
 * The lexical `..` check is not enough on its own: a symlink inside the
 * checkout can point elsewhere. The deepest existing path is therefore resolved
 * through symlinks and required to stay under the real base. A link that stays
 * inside is fine. If the base or the target's ancestors cannot be resolved, the
 * lexical result is returned.
 */
export function resolveWithin(base: string, relative: string): string {
  const target = path.resolve(base, relative);
  if (outside(base, target)) throw escapeError(relative);

  let baseReal: string;
  try {
    baseReal = fs.realpathSync(base);
  } catch {
    return target;
  }

  const existing = nearestRealPath(target);
  if (existing !== null && outside(baseReal, existing)) {
    throw escapeError(relative);
  }
  return target;
}

function marketplacesRoot(): string {
  return getMarketplacesDirectory();
}

export function marketplaceCacheDir(name: string): string {
  return path.join(marketplacesRoot(), sanitizeSegment(name));
}

export async function gitClone(
  deps: MarketplaceDeps,
  url: string,
  target: string,
  source: { ref?: string; sparsePaths?: string[] },
): Promise<CommandResult> {
  if (source.ref && !isSafeGitRef(source.ref)) {
    throw new MarketplaceFetchError(
      t("plugins.couldNotFetch", { reason: `unsafe ref "${source.ref}"` }),
    );
  }
  const args = ["clone", "--depth", "1"];
  if (source.ref) args.push("--branch", source.ref);
  if (source.sparsePaths?.length) {
    args.push("--filter=blob:none", "--no-checkout");
  } else {
    args.push("--recurse-submodules", "--shallow-submodules");
  }
  // `--` keeps a url beginning with "-" from being parsed as a git option.
  args.push("--", url, target);
  const cloned = await deps.run("git", args, {
    env: GIT_NO_PROMPT_ENV,
    cwd: path.dirname(target),
  });
  if (cloned.code !== 0 || !source.sparsePaths?.length) return cloned;
  await deps.run(
    "git",
    ["sparse-checkout", "set", "--cone", "--", ...source.sparsePaths],
    { env: GIT_NO_PROMPT_ENV, cwd: target },
  );
  return deps.run("git", ["checkout", "HEAD"], {
    env: GIT_NO_PROMPT_ENV,
    cwd: target,
  });
}

/** Pull first; a checkout that cannot be updated is replaced, not abandoned. */
export async function ensureGitCheckout(
  deps: MarketplaceDeps,
  urls: string[],
  target: string,
  source: { ref?: string; sparsePaths?: string[] },
): Promise<{ reused: boolean }> {
  if (fs.existsSync(path.join(target, ".git"))) {
    const ref = source.ref ?? "HEAD";
    if (!isSafeGitRef(ref)) {
      throw new MarketplaceFetchError(
        t("plugins.couldNotFetch", { reason: `unsafe ref "${ref}"` }),
      );
    }
    // `git pull` parses options after the remote even past `--`, so fetch is
    // used: `--end-of-options` stops option parsing before the ref.
    const fetched = await deps.run(
      "git",
      ["fetch", "--depth", "1", "origin", "--end-of-options", ref],
      {
        env: GIT_NO_PROMPT_ENV,
        cwd: target,
      },
    );
    const checkedOut =
      fetched.code === 0
        ? await deps.run("git", ["checkout", "--detach", "FETCH_HEAD"], {
            env: GIT_NO_PROMPT_ENV,
            cwd: target,
          })
        : fetched;
    if (fetched.code === 0 && checkedOut.code === 0) return { reused: true };
    fs.rmSync(target, { recursive: true, force: true });
  } else {
    fs.mkdirSync(path.dirname(target), { recursive: true });
  }
  let last: CommandResult | null = null;
  for (const url of urls) {
    last = await gitClone(deps, url, target, source);
    if (last.code === 0) return { reused: false };
    fs.rmSync(target, { recursive: true, force: true });
  }
  throw new MarketplaceFetchError(
    t("plugins.couldNotFetch", {
      reason: (last?.stderr || t("plugins.noAttemptMade")).trim(),
    }),
  );
}

function gitUrls(source: { url: string; ref?: string }): string[] {
  return [source.url];
}

/**
 * The clone candidates for a github repository, most likely to work first: a
 * configured key means ssh, otherwise https with ssh as the fallback.
 */
export async function githubCloneUrls(
  deps: MarketplaceDeps,
  repo: string,
): Promise<string[]> {
  const [ssh, https] = githubUrls(repo);
  return (await deps.sshConfiguredForGitHub()) ? [ssh, https] : [https, ssh];
}

export function githubUrls(repo: string): string[] {
  if (!GITHUB_REPO.test(repo)) {
    throw new MarketplaceFetchError(
      t("plugins.couldNotFetch", { reason: `invalid github repo "${repo}"` }),
    );
  }
  return [`git@github.com:${repo}.git`, `https://github.com/${repo}.git`];
}

async function fetchToCache(
  deps: MarketplaceDeps,
  url: string,
  headers: Record<string, string>,
  cacheDir: string,
): Promise<string> {
  const payload = await deps.fetchJson(url, {
    "User-Agent": "TNT-Plugin-Manager",
    ...headers,
  });
  const manifestPath = path.join(cacheDir, MANIFEST_RELPATH);
  fs.mkdirSync(path.dirname(manifestPath), { recursive: true });
  fs.writeFileSync(manifestPath, `${JSON.stringify(payload, null, 2)}\n`);
  return manifestPath;
}

/**
 * Extract a packed npm tarball into the cache.
 *
 * `npm pack` runs locally, but the archive's contents are still not ours:
 * `core/util/safeTarball` reads every entry before writing, rejects links and
 * paths outside `package/`, and bounds the uncompressed size, so a hostile
 * tarball cannot write outside the cache or fill the disk.
 */
export async function unpackNpm(
  deps: MarketplaceDeps,
  pkg: string,
  cacheDir: string,
): Promise<string> {
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-npm-"));
  try {
    // A package spec beginning with "-" would be parsed as an npm option;
    // reject it rather than pass remote content through argv.
    if (pkg.startsWith("-")) {
      throw new MarketplaceFetchError(
        t("plugins.npmPackFailed", {
          pkg,
          reason: "package spec may not begin with '-'",
        }),
      );
    }
    // `--ignore-scripts` keeps `npm pack` from running a package's `prepare`
    // lifecycle script, which would execute remote code before any inspection.
    const packed = await deps.run(
      "npm",
      ["pack", "--json", "--ignore-scripts", "--", pkg],
      {
        cwd: workDir,
        env: {},
      },
    );
    if (packed.code !== 0) {
      throw new MarketplaceFetchError(
        t("plugins.npmPackFailed", {
          pkg,
          reason: packed.stderr.trim() || packed.stdout.trim(),
        }),
      );
    }
    const archive =
      parseNpmPackFilename(packed.stdout) ??
      fs
        .readdirSync(workDir)
        .filter((f) => f.endsWith(".tgz"))
        .sort()
        .pop();
    if (!archive) {
      throw new MarketplaceFetchError(t("plugins.npmPackNoArchive", { pkg }));
    }
    try {
      await safeExtractTarball(path.join(workDir, archive), cacheDir);
    } catch (error) {
      throw new MarketplaceFetchError(
        t("plugins.couldNotUnpack", {
          archive,
          reason: error instanceof Error ? error.message : String(error),
        }),
      );
    }
    return path.join(cacheDir, "package", MANIFEST_RELPATH);
  } finally {
    fs.rmSync(workDir, { recursive: true, force: true });
  }
}

export function parseNpmPackFilename(stdout: string): string | null {
  const trimmed = stdout.trim();
  if (!trimmed) return null;
  try {
    const parsed = JSON.parse(trimmed);
    const name = Array.isArray(parsed) ? parsed[0]?.filename : parsed?.filename;
    return typeof name === "string" ? name : null;
  } catch {
    // Older npm prints a bare filename rather than JSON.
    return /^\S+\.tgz$/.test(trimmed) ? trimmed : null;
  }
}

/**
 * Resolve a marketplace source to a manifest path on disk. `existing` lets an
 * unchanged checkout skip the network entirely.
 */
export async function resolveMarketplaceSource(
  source: MarketplaceSource,
  name: string,
  deps: MarketplaceDeps,
  existing?: KnownMarketplace,
): Promise<ResolvedMarketplace> {
  const cacheDir = marketplaceCacheDir(name);
  const reusedCheckout =
    isSameSource(existing?.source, source) && fs.existsSync(cacheDir);

  switch (source.source) {
    case "file": {
      const absolute = path.resolve(source.path);
      return {
        manifestPath: absolute,
        cacheDir: path.dirname(path.dirname(absolute)),
        reused: true,
      };
    }
    case "directory": {
      const absolute = path.resolve(source.path);
      return {
        manifestPath: path.join(absolute, MANIFEST_RELPATH),
        cacheDir: absolute,
        reused: true,
      };
    }
    case "url": {
      if (reusedCheckout && existing) {
        const cached = path.join(existing.installLocation);
        if (fs.existsSync(cached)) {
          return { manifestPath: cached, cacheDir, reused: true };
        }
      }
      const manifestPath = await fetchToCache(
        deps,
        source.url,
        source.headers ?? {},
        cacheDir,
      );
      return { manifestPath, cacheDir, reused: false };
    }
    case "github": {
      if (!deps.gitAvailable()) {
        throw new MarketplaceFetchError(t("plugins.gitMissingGithub"));
      }
      const candidates = await githubCloneUrls(deps, source.repo);
      const { reused } = await ensureGitCheckout(deps, candidates, cacheDir, {
        ref: source.ref,
        sparsePaths: source.sparsePaths,
      });
      const manifestPath = source.path
        ? resolveWithin(cacheDir, source.path)
        : path.join(cacheDir, MANIFEST_RELPATH);
      return { manifestPath, cacheDir, reused };
    }
    case "git": {
      if (!deps.gitAvailable()) {
        throw new MarketplaceFetchError(t("plugins.gitMissingGit"));
      }
      const { reused } = await ensureGitCheckout(
        deps,
        gitUrls(source),
        cacheDir,
        { ref: source.ref, sparsePaths: source.sparsePaths },
      );
      const manifestPath = source.path
        ? resolveWithin(cacheDir, source.path)
        : path.join(cacheDir, MANIFEST_RELPATH);
      return { manifestPath, cacheDir, reused };
    }
    case "npm": {
      const manifestPath = await unpackNpm(deps, source.package, cacheDir);
      return { manifestPath, cacheDir, reused: false };
    }
  }
}
