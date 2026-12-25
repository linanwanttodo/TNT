import fs from "fs";
import path from "path";

export interface WalkOptions {
  /** Directory (or file) the listing starts at. */
  root: string;
  /** Directory the ignore chain starts from (defaults to root). */
  workspaceRoot?: string;
  /** File globs to include; every file when omitted. */
  includeGlobs?: string[];
  /** ripgrep-style globs to exclude. */
  excludeGlobs?: string[];
  /** Permission policy globs; files matching them are never returned. */
  deniedGlobs?: string[];
  includeHiddenFiles?: boolean;
  includeHiddenDirs?: boolean;
  respectIgnoreFiles?: boolean;
  maxFiles?: number;
  signal?: AbortSignal;
}

export interface WalkedFile {
  /** Absolute path on disk. */
  path: string;
  /** Path relative to the walk root, using forward slashes. */
  relative: string;
}

interface IgnoreRule {
  regex: RegExp;
  negated: boolean;
  dirOnly: boolean;
}

interface IgnoreLayer {
  /** Absolute directory the layer's patterns are anchored to. */
  dir: string;
  /** Path from the walk root to `dir`, or undefined for an ancestor layer. */
  prefix: string | undefined;
  rules: IgnoreRule[];
}

function toPosix(value: string): string {
  return value.split(path.sep).join("/");
}

function normalizeGlob(glob: string): string {
  return glob.replace(/\\/g, "/").replace(/^\.\//, "");
}

function expandBraces(pattern: string): string[] {
  const open = pattern.indexOf("{");
  if (open === -1) return [pattern];
  const close = pattern.indexOf("}", open);
  if (close === -1) return [pattern];
  const before = pattern.slice(0, open);
  const options = pattern.slice(open + 1, close).split(",");
  const after = pattern.slice(close + 1);
  return options.flatMap((option) =>
    expandBraces(`${before}${option}${after}`),
  );
}

function globBodyToRegExp(pattern: string): string {
  let source = "";
  for (let index = 0; index < pattern.length; index++) {
    const char = pattern[index];
    if (char === "*") {
      if (pattern[index + 1] === "*") {
        let next = index + 2;
        while (pattern[next] === "*") next++;
        if (pattern[next] === "/") {
          source += "(?:.*/)?";
          index = next;
        } else {
          source += ".*";
          index = next - 1;
        }
        continue;
      }
      source += "[^/]*";
      continue;
    }
    if (char === "?") {
      source += "[^/]";
      continue;
    }
    if (char === "[") {
      const close = pattern.indexOf("]", index + 1);
      if (close === -1) {
        source += "\\[";
        continue;
      }
      let body = pattern.slice(index + 1, close);
      if (body.startsWith("!")) body = `^${body.slice(1)}`;
      source += `[${body.replace(/\\/g, "\\\\")}]`;
      index = close;
      continue;
    }
    if (/[.+^$|()\\]/.test(char)) {
      source += `\\${char}`;
      continue;
    }
    source += char;
  }
  return source;
}

interface CompiledGlob {
  matcher: RegExp;
  basenameOnly: boolean;
}

function compileGlob(glob: string): CompiledGlob {
  const normalized = normalizeGlob(glob);
  const pattern = normalized.startsWith("/") ? normalized.slice(1) : normalized;
  const alternatives = expandBraces(pattern).map(globBodyToRegExp);
  return {
    matcher: new RegExp(`^(?:${alternatives.join("|")})$`),
    basenameOnly: !pattern.includes("/"),
  };
}

/** Matches one file path against a compiled ripgrep-style include glob. */
function matchesGlob(glob: CompiledGlob, relative: string): boolean {
  if (glob.basenameOnly) {
    const base = relative.slice(relative.lastIndexOf("/") + 1);
    return glob.matcher.test(base);
  }
  return glob.matcher.test(relative);
}

interface CompiledIgnoreRule {
  regex: RegExp;
  negated: boolean;
  dirOnly: boolean;
}

/**
 * Translates one gitignore line into a matcher. A pattern with a slash is
 * anchored to its directory; one without matches a path component at any
 * depth. Negation is handled by the caller in rule order.
 */
function compileIgnorePattern(line: string): CompiledIgnoreRule | undefined {
  let pattern = line.replace(/\r$/, "").trim();
  if (pattern === "" || pattern.startsWith("#")) return undefined;
  let negated = false;
  if (pattern.startsWith("!")) {
    negated = true;
    pattern = pattern.slice(1);
  }
  if (pattern.startsWith("\\#") || pattern.startsWith("\\!")) {
    pattern = pattern.slice(1);
  }
  let dirOnly = false;
  if (pattern.endsWith("/")) {
    dirOnly = true;
    pattern = pattern.slice(0, -1);
  }
  let anchored = false;
  if (pattern.startsWith("/")) {
    anchored = true;
    pattern = pattern.slice(1);
  } else if (pattern.includes("/")) {
    anchored = true;
  }
  if (pattern === "") return undefined;
  if (pattern.includes("/")) anchored = true;
  const body = globBodyToRegExp(pattern);
  const source = anchored ? `^(?:${body})$` : `(?:^|/)(?:${body})$`;
  try {
    return { regex: new RegExp(source), negated, dirOnly };
  } catch {
    return undefined;
  }
}

function compileIgnoreFile(patterns: string[]): IgnoreRule[] {
  const rules: IgnoreRule[] = [];
  for (const pattern of patterns) {
    const compiled = compileIgnorePattern(pattern);
    if (compiled) rules.push(compiled);
  }
  return rules;
}

function excluderMatches(
  excluders: CompiledGlob[],
  relative: string,
  dir: boolean,
): boolean {
  if (excluders.length === 0) return false;
  const candidates = dir ? [relative, `${relative}/`] : [relative];
  for (const excluder of excluders) {
    if (excluder.basenameOnly) {
      if (matchesGlob(excluder, relative)) return true;
    } else if (
      candidates.some((candidate) => excluder.matcher.test(candidate))
    ) {
      return true;
    }
  }
  return false;
}

function readIgnoreFile(dir: string, name: string): string[] | undefined {
  const file = path.join(dir, name);
  let text: string;
  try {
    text = fs.readFileSync(file, "utf-8");
  } catch {
    return undefined;
  }
  return text.split(/\r?\n/);
}

function layerForDirectory(
  dir: string,
  respectIgnoreFiles: boolean,
  prefix?: string,
): IgnoreLayer | undefined {
  if (!respectIgnoreFiles) return undefined;
  const patterns: string[] = [];
  for (const name of [".gitignore", ".ignore"]) {
    const found = readIgnoreFile(dir, name);
    if (found) patterns.push(...found);
  }
  const rules = compileIgnoreFile(patterns);
  if (rules.length === 0) return undefined;
  return { dir, prefix, rules };
}

function ancestorLayers(
  root: string,
  workspaceRoot: string,
  respectIgnoreFiles: boolean,
): IgnoreLayer[] {
  if (!respectIgnoreFiles) return [];
  const rootResolved = path.resolve(root);
  const stop = path.resolve(workspaceRoot);
  const insideRoot = path.relative(stop, rootResolved);
  if (
    rootResolved === stop ||
    insideRoot.startsWith("..") ||
    path.isAbsolute(insideRoot)
  ) {
    return [];
  }
  let current = path.dirname(rootResolved);
  const directories: string[] = [];
  for (;;) {
    directories.push(current);
    if (current === stop) break;
    const parent = path.dirname(current);
    if (parent === current) return [];
    current = parent;
  }
  const layers: IgnoreLayer[] = [];
  // Outermost first, so a closer ignore file can override an outer one.
  for (const dir of directories.reverse()) {
    const layer = layerForDirectory(dir, respectIgnoreFiles);
    if (layer) layers.push(layer);
  }
  return layers;
}

/** -1 = no rule matched, 0 = explicitly kept, 1 = ignored. */
function layerDecision(
  layer: IgnoreLayer,
  relative: string,
  dir: boolean,
): -1 | 0 | 1 {
  let decision: -1 | 0 | 1 = -1;
  for (const rule of layer.rules) {
    if (rule.dirOnly && !dir) continue;
    if (!rule.regex.test(relative)) continue;
    decision = rule.negated ? 0 : 1;
  }
  return decision;
}

function ignoredByLayers(
  layers: IgnoreLayer[],
  relativeFromRoot: string,
  absolute: string,
  dir: boolean,
): boolean {
  for (let index = layers.length - 1; index >= 0; index--) {
    const layer = layers[index];
    let relative: string;
    if (layer.prefix === undefined) {
      relative = toPosix(path.relative(layer.dir, absolute));
      if (!relative || relative.startsWith("..") || path.isAbsolute(relative)) {
        continue;
      }
    } else if (layer.prefix === "") {
      relative = relativeFromRoot;
    } else if (relativeFromRoot.startsWith(`${layer.prefix}/`)) {
      relative = relativeFromRoot.slice(layer.prefix.length + 1);
    } else {
      continue;
    }
    const decision = layerDecision(layer, relative, dir);
    if (decision === 1) return true;
    if (decision === 0) return false;
  }
  return false;
}

/**
 * Lists files under one root without spawning a search program. Ignore files
 * are read per directory, the same way ripgrep applies `.gitignore` along the
 * path, and hidden directories stay unvisited unless the caller asks for them.
 */
export function walkFiles(options: WalkOptions): WalkedFile[] {
  const root = path.resolve(options.root);
  let rootStat: fs.Stats;
  try {
    rootStat = fs.statSync(root);
  } catch {
    return [];
  }
  const includeGlobs = (options.includeGlobs ?? [])
    .filter(Boolean)
    .map(compileGlob);
  const excluders = [
    ...(options.excludeGlobs ?? []),
    ...(options.deniedGlobs ?? []),
  ]
    .filter(Boolean)
    .map(compileGlob);
  const respect = options.respectIgnoreFiles !== false;
  const includeHiddenFiles = options.includeHiddenFiles === true;
  const includeHiddenDirs = options.includeHiddenDirs === true;
  const maxFiles = options.maxFiles ?? Number.POSITIVE_INFINITY;

  const matchesInclude = (relative: string): boolean =>
    includeGlobs.length === 0 ||
    includeGlobs.some((glob) => matchesGlob(glob, relative));

  if (rootStat.isFile()) {
    const relative = path.basename(root);
    if (!matchesInclude(relative)) return [];
    if (excluderMatches(excluders, relative, false)) return [];
    return [{ path: root, relative }];
  }

  const layers = ancestorLayers(root, options.workspaceRoot ?? root, respect);
  const files: WalkedFile[] = [];

  const visit = (dir: string, relativeDir: string): void => {
    if (files.length >= maxFiles) return;
    if (options.signal?.aborted) return;
    const localLayer = layerForDirectory(dir, respect, relativeDir);
    if (localLayer) layers.push(localLayer);
    try {
      let entries: fs.Dirent[];
      try {
        entries = fs.readdirSync(dir, { withFileTypes: true });
      } catch {
        return;
      }
      for (const entry of entries) {
        if (files.length >= maxFiles) return;
        if (options.signal?.aborted) return;
        const name = entry.name;
        const absolute = relativeDir
          ? path.join(dir, name)
          : path.join(root, name);
        const relative = relativeDir ? `${relativeDir}/${name}` : name;
        if (entry.isDirectory()) {
          if (name.startsWith(".") && !includeHiddenDirs) continue;
          if (excluderMatches(excluders, relative, true)) continue;
          if (ignoredByLayers(layers, relative, absolute, true)) continue;
          visit(absolute, relative);
          continue;
        }
        if (!entry.isFile()) continue;
        if (name.startsWith(".") && !includeHiddenFiles) continue;
        if (excluderMatches(excluders, relative, false)) continue;
        if (ignoredByLayers(layers, relative, absolute, false)) continue;
        if (!matchesInclude(relative)) continue;
        files.push({ path: absolute, relative });
      }
    } finally {
      if (localLayer) layers.pop();
    }
  };

  visit(root, "");
  return files;
}
