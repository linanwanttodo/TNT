import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

/**
 * What the shipped bundle evaluates before it can answer a prompt.
 *
 * The CLI starts at `dist/tnt.js`, which awaits one dynamic import of the entry
 * chunk; everything that chunk reaches through *static* imports is parsed and
 * run on every start, whether or not the session ever needs it. Two rounds of
 * laziness work (the provider registries, the retrieval service) bought that,
 * and a single new top-level `import` in a startup file gives it back without
 * any test noticing - which is why the `DocsService` static embeddings field was
 * left alone: measured here, the embeddings provider is not in this graph at all.
 *
 * The graph is read from the built bundle rather than from source, because the
 * bundler is what decides it: a source file can be imported statically by
 * something else and still land behind a chunk boundary.
 */
const dist = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
  "dist",
);
const LAUNCHER = "tnt.js";

/** Static edges only: `from "./x.js"` and a bare `import "./x.js"`. */
function staticImports(file: string): string[] {
  const source = readChunk(file);
  const found = new Set<string>();
  for (const match of source.matchAll(/from\s*"(\.\/[^"]+\.js)"/g)) {
    found.add(match[1].slice(2));
  }
  for (const match of source.matchAll(/^import\s*"(\.\/[^"]+\.js)"/gm)) {
    found.add(match[1].slice(2));
  }
  return [...found];
}

function readChunk(file: string): string {
  try {
    return fs.readFileSync(path.join(dist, file), "utf-8");
  } catch {
    return "";
  }
}

/** The entry chunk the launcher awaits, then everything it statically pulls in. */
function eagerGraph(): string[] {
  const launcher = readChunk(LAUNCHER);
  const roots = [...launcher.matchAll(/import\(\s*"\.\/([^"]+\.js)"/g)].map(
    (match) => match[1] as string,
  );
  const seen = new Set<string>();
  const stack = [...roots];
  while (stack.length > 0) {
    const chunk = stack.pop() as string;
    if (seen.has(chunk)) {
      continue;
    }
    seen.add(chunk);
    stack.push(...staticImports(chunk));
  }
  return [...seen];
}

function bytesOf(chunks: string[]): number {
  return chunks.reduce(
    (total, chunk) =>
      total +
      (fs.existsSync(path.join(dist, chunk))
        ? fs.statSync(path.join(dist, chunk)).size
        : 0),
    0,
  );
}

describe("the bundle's eager startup graph", () => {
  // The graph is a property of the build, and `dist` is what the CLI loads. A
  // checkout that has not been built says so instead of measuring nothing.
  const built = fs.existsSync(path.join(dist, LAUNCHER));
  const chunks = built ? eagerGraph() : [];
  const bytes = built ? bytesOf(chunks) : 0;

  it("is measured against a built bundle", (ctx) => {
    if (!built) {
      ctx.skip();
    }
    // An unbuilt checkout reports itself as skipped, which is visible; this is
    // the case that catches a walk that found *nothing* - a renamed entry chunk
    // or a launcher that no longer awaits it would otherwise make the two
    // ceilings below pass by measuring an empty set.
    expect(chunks).toContain("index.js");
    expect(chunks.length).toBeGreaterThanOrEqual(10);
    expect(bytes).toBeGreaterThanOrEqual(500_000);
  });

  it("stays inside the measured budget of chunks and bytes", (ctx) => {
    if (!built) {
      ctx.skip();
    }
    // Re-measured on this tree: 28 chunks, 983,700 bytes. The eager set is
    // still the light startup spine - option parsing, the service container,
    // i18n, session paths, telemetry - but it now splits into more chunks and
    // carries the config-parsing stack (comment-json/yaml/esprima in service of
    // core/config/types) plus the i18n dictionary. The heavy modules stay lazy:
    // LanceDbIndex + the chunker sit in a 3.8 MB chunk the launcher only
    // dynamic-imports, DocsService in a 918 KB one. The headroom is for a
    // dependency bump, not for a new startup import.
    //
    // The 27th chunk is not a new startup import: `core/util/env` moved out of
    // `src/` into the shared package, so the same module that used to fold into
    // the entry chunk is now behind the package boundary and esbuild splits it
    // into its own 1.3 KB chunk (measured 2026-12-23 across that move: 26 ->
    // 27 chunks, 974,612 -> 968,758 bytes, because the module is shared with a
    // lazy chunk instead of duplicated). The ceiling moves by that one chunk and
    // the byte budget is unchanged below.
    //
    // The 28th chunk came from the memory work: making the config context
    // providers, the retrieval tokenizer and the MCP client lazily imported
    // moved three shared modules out of the entry chunk into their own split
    // chunks (measured 2026-12-24: 27 -> 28 chunks, 993,583 -> 995,923 bytes,
    // and the runtime loads fewer megabytes because those lazy chunks are not
    // evaluated at startup). The 29th is the session logger: `utils/logger` is
    // `core/util/log` now, so it splits out of the entry chunk and shares
    // winston with the lazy chunks instead (28 -> 29 chunks, 995,923 ->
    // 1,000,100 bytes). The byte budget below is unchanged.
    //
    // The 30th and 31st chunks landed on main after that note (the usage
    // ledger stays behind a dynamic import in both hosts): measured 31 chunks
    // on 2026-12-24 after merging main into the usage branch. No new eager
    // module is added by the usage work itself.
    //
    // The engine move introduces split chunks of its own (shared modules now
    // live in core); measured 33 chunks on Windows in CI, with the byte ceiling
    // still holding. The 34th chunk is the ssh command module split out of the
    // shared core import set for its lazy import from the CLI entrypoint.
    expect(chunks.length).toBeLessThanOrEqual(34);
    expect(bytes).toBeLessThanOrEqual(1_500_000);
  });

  it("keeps the heavy modules behind a dynamic import", (ctx) => {
    if (!built) {
      ctx.skip();
    }
    // Chunk *names* are the bundler's business and move with it, so this looks
    // for what only those modules say: an embeddings model id, the vector-store
    // index's internal tag, the grammar directory the chunker reads, the docs
    // index class. Markers must survive minification AND not appear in eager
    // code as a comment or path literal - `all-MiniLM-L6-v2` once tripped this
    // from a JSDoc block in core/config/types.ts, and `lancedb` from the
    // getLanceDbPath() directory name, while the real modules stayed lazy.
    const markers = [
      "all-MiniLM-L6-v2",
      "lancedb_sqlite_artifact_id_column",
      "tree-sitter-wasms",
      "DocsService",
    ];
    for (const chunk of chunks) {
      const source = readChunk(chunk);
      for (const marker of markers) {
        expect(
          source.includes(marker),
          `${marker} is evaluated on every start (found in ${chunk}); it belongs behind an import()`,
        ).toBe(false);
      }
    }
  });
});
