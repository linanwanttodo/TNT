import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

/**
 * `core/index.d.ts` is the CLI's public view of the engine: bare `core` imports
 * resolve to it (`extensions/cli/tsconfig.json` maps `core` into `core/dist`, and
 * no built `index.d.ts` exists there, so extension substitution lands on this
 * file). Nothing generates it - there is no `core/index.ts` - so it grows only
 * when someone types into it.
 *
 * That is the shape a ratchet is for: the numbers below are a decision, not a
 * measurement to keep up with. A round that needs another export adds one and
 * moves the number in the same commit, which is the one moment anyone looks at
 * how large this surface has become. Measured 2026-12-19: the skill catalog
 * added two optional fields to Skill (2340 -> 2345). Measured 2026-12-20: the
 * shared command registry added its re-export and exports (2345 -> 2360), and
 * merging main with the skill catalog's group fields took it to 2368; merging
 * main's later attachment surface on top took it to 2389; ACP kernel
 * persistence added the optional `acpKernelId` field and its doc comment to
 * `Session` (2389 -> 2395); main's workflow/meeting vocabulary and
 * autonomous heartbeat brought it to 2399, and adding `acpKernelId` on top
 * made 2405.
 */
const packageRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const SURFACE = path.resolve(packageRoot, "..", "..", "core", "index.d.ts");

const source = fs.readFileSync(SURFACE, "utf-8");
const lines = source.split("\n");

/** Top-level declarations, by the keyword that introduces them. */
function declarations(kind: string): number {
  return lines.filter((line) => line.startsWith(`export ${kind} `)).length;
}

describe("the public type surface the CLI compiles against", () => {
  it("is the file the CLI actually resolves", () => {
    // A floor, because every count below would be zero on the wrong file - or
    // on an empty one - and zero reads as a clean pass.
    expect(lines.length).toBeGreaterThanOrEqual(2_000);
    // Measured 2026-12-20: merging main after the command-registry round,
    // the phase-2 command vocabulary, the session metadata mirrors, and the
    // Merge 2026-12-21: main's editor host known context window on ILLM plus
    // workflow/meeting, composer and voice vocabulary with the ACP shell
    // protocol brought the split count to 2,412 including the trailing newline
    // (2,411 lines + the empty final split).
    expect(lines.length).toBeLessThanOrEqual(2_412);
  });

  it("keeps its declaration counts where the last round left them", () => {
    // Measured 2026-11-09: the team-run ledger added two interfaces and three
    // type aliases (128 -> 130, 51 -> 54); the persisted goal lifecycle added
    // four interfaces (130 -> 134). Measured 2026-11-17: the session usage
    // ledger added one interface and one type alias for the per-agent rows and
    // the compaction reduction buckets (134 -> 135, 54 -> 55). Measured
    // 2026-11-26: team intercom added one interface (135 -> 136).
    // Measured 2026-12-20: the shared command registry moved its vocabulary to
    // core and core re-exported it here (one `export type { ... } from` line),
    // and the types the registry and its hosts import from this file are now
    // exported (DiffChar, McpUiState, ToolCallState, Reasoning,
    // StreamDiffLinesPayload): 138 -> 142 interfaces, 56 -> 58 type aliases
    // (the re-export line itself starts with `export type `). Content-addressed
    // attachments added AttachmentRef (one interface) and AttachmentMessagePart
    // (one type alias) to the message-part union: 142 -> 143 interfaces,
    // 58 -> 59 type aliases. The kinds are pinned separately so a rewrite that
    // swaps an interface for a class moves a number instead of passing silently.
    expect(declarations("interface")).toBe(143);
    expect(declarations("type")).toBe(59);
    expect(declarations("class")).toBe(3);
    expect(declarations("enum")).toBe(2);
  });
});
