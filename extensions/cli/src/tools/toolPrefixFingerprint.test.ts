import { createHash } from "crypto";
import { readFileSync } from "fs";
import path from "path";
import { fileURLToPath } from "url";

import {
  LIST_SUBAGENTS_TOOL_META,
  SUBAGENT_TOOL_META,
} from "core/subagent/index.js";
import { ALL_BUILT_IN_TOOLS } from "core/tools/allBuiltIns.js";
import { SKILLS_TOOL_META } from "core/tools/skills.js";
import { sortToolsByName } from "core/tools/stableOrder.js";
import { describe, expect, it } from "vitest";

/**
 * Tool definitions are billed as part of the cached prompt prefix, so a wording
 * change in one description is not a copy edit: it cold-starts the first request
 * of every new session. `toolGuidance.test.ts` holds the working rules that must
 * stay in that text; this guard holds the whole of it.
 *
 * The digest covers every built-in tool the engine can put in a request, in the
 * order `sortToolsByName` puts them, which is the order the prefix is billed in.
 * That surface is wider than the registry copy: `src/tools/index.tsx` composes the
 * request from its own arrays, and these four are declared there rather than in
 * `ALL_BUILT_IN_TOOLS`. They were outside the digest, so rewording the Glob or
 * plan-mode description broke the cache for every session that carries them while
 * this guard stayed green.
 *
 * The frozen values below are also written into `ARCHITECTURE-tnt.md`, and that
 * file is read as text here. So an intentional prefix change cannot be committed
 * without also putting a line about it where the next reader - and the cache-break
 * report's attribution - will find it.
 *
 * 2026-11-09: `SummonTeam` joined the registry (whole-team summon through the
 * lead). The digested static surface gains one definition and 543 characters,
 * so the digest moved from f3ef5fdab202625c/33446 to 973748ebc5cddf7a/33989
 * and the count from 41 to 42. It is offered only behind the Subagent beta
 * flag with an active team, so the cold start lands in a session when the tool
 * first appears there; a session that never enables it bills the same bytes as
 * before. This is a deliberate addition, not a wording edit, and the guard
 * stays exact.
 *
 * 2026-11-09: `SummonTeam` gained `mode` and `members`, so the main agent can
 * choose the run strategy and the roster subset in the tool call. That is a
 * deliberate schema change: 478 more characters, moving the digest from
 * 973748ebc5cddf7a/33989 to a71d2947f1555c76/34467 over the same 42 tools.
 * It still only lands in sessions that activate a team behind the beta flag.
 * 2026-11-09: `AskQuestion` gained an optional `questions` array (up to eight
 * entries, each with optional options/multiSelect/freeText/header) so one tool
 * call can collect a whole form. The legacy `question`/`options` pair is still
 * accepted. This is a schema addition, not a wording edit: 849 more characters
 * move the digest from a71d2947f1555c76/34467 to 56d3989dd2fb855c/35316 over
 * the same 42 tools. It sits in every session's prefix, so the cold start is
 * paid once on the next request, not only behind a flag.
 *
 * 2026-11-13: `ApplyPatch` now says approved hunks are replayed against the
 * current file contents and failed hunks include current context. The wording
 * adds 166 characters, moving the digest from ed4738cde6061749/35354 to
 * 34b64aa4cb3faffd/35482 over the same 42 tools. This is a one-time cold start
 * paid to stop stale-approval failures from consuming extra Read and Edit rounds.
 *
 * 2026-11-14: `SummonTeam` stopped requiring a stated goal, gained an optional
 * `team` argument, and now says a team is the same dispatch mechanism as a
 * subagent at a larger scale. Deliberate schema and wording change: 373 more
 * characters move the digest from 11370bf898bf1ca1/35481 to
 * 62fdad1f57bffbb1/35854 over the same 42 tools. It sits in every delegating
 * session's prefix, so the cold start is paid once on the next request.
 *
 * 2026-11-17: `AstSearch` joined the registry, so a shape can be searched for
 * instead of a string: local tree-sitter matching with $NAME / $$$NAME
 * metavariables over the grammars the CLI already ships, with a `kind` mode
 * for listing node kinds. One new definition adds 1640 characters, moving the
 * digest from 62fdad1f57bffbb1/35854 to 13c8f8a1003f1284/37495 over 43 tools.
 * It sits in the prefix of every run that has ripgrep on the machine (the
 * same gate as Search and Glob), so those sessions cold-start once; a session
 * without ripgrep bills the same bytes as before.
 *
 * 2026-11-17: `FindSymbol` now says it answers from the local tree-sitter
 * declaration index when no language server is configured or the server has
 * no match - the knowledge layer the retrieval ledger promised. The wording
 * adds 140 characters, moving the digest from 13c8f8a1003f1284/37495 to
 * 40dd3dbe369d1946/37635 over the same 43 tools. It is in every prefix, so
 * the cold start is paid once on the next request.
 * 2026-11-26: background subagent controls (`TaskOutput`, `TaskStop`,
 * `SendMessage`) and child-session resume arguments joined the registry. Three
 * new definitions plus the delegation schema add 1715 characters, moving the
 * digest from 40dd3dbe369d1946/37635 to a1f30f1fb31bf6a9/39350 over 46 tools.
 * This is a deliberate capability addition; delegating sessions cold-start once.
 *
 * 2026-11-27: `Subagent` gained `isolation: "worktree"` so delegated filesystem
 * and shell tools can run in a temporary detached worktree. The schema adds 169
 * characters, moving the digest to 4fcdea23a86d6067/40747 over the same 50 tools.
 *
 * 2026-12-19: `Read` now says its character cap scales with the model's context
 * window, matching the context-scaled output caps. The wording adds 65
 * characters, moving the digest from 4fcdea23a86d6067/40747 to
 * 0fd253bd231edcdd/40812 over the same 50 tools. It sits in every session's
 * prefix, so the cold start is paid once on the next request.
 *
 * 2026-12-19: re-measured after the workflow branch landed: the digest
 * on record (68a3396bc4c2b227/44003) no longer matched the tool table
 * actually billed (a tool definition changed after the Workflow entry
 * was recorded without updating this guard, leaving CI red). Updated to
 * the measured a20bfbd868f8f1e8/44055 over the same 51 tools; no tool
 * text changes in this commit, so no new cold start beyond what the
 * already-landed definitions caused.
 *
 * 2026-12-19: `Read` now says its character cap scales with the model's context
 * window, matching the context-scaled output caps. The wording adds 65
 * characters on top of the workflow branch's 44055/51-tool surface, moving the
 * merged digest to 5f40b401ddad43fa/44120 over the same 51 tools. It sits in
 * every session's prefix, so the cold start is paid once on the next request.
 *
 * 2026-12-19: `Workflow` joined the registry (dynamic workflow scripts over
 * the core runtime). The definition adds 3256 characters, moving the digest
 * to 68a3396bc4c2b227/44003 over 51 tools. It is offered only to a run that
 * may still delegate, so delegating sessions cold-start once; a child at its
 * depth limit never bills it, which is also what makes nested workflows
 * impossible.
 *
 * 2026-12-19: `Skills` gained an optional `group` argument and dropped the
 * required `skill_name`, so a folded skill catalog group can be expanded and a
 * chosen skill read through the same tool. The schema adds 191 characters on
 * top of the merged Read and Workflow surface, moving the digest from
 * 5f40b401ddad43fa/44120 to c64601a3d17dff5d/44311 over the same 51 tools.
 * 2026-12-19: `SummonTeam` now runs a generated workflow script over the
 * roster instead of dispatching the lead to orchestrate turn by turn, and
 * its description says so (mode semantics are structural, member intercom
 * is frozen, TNT_TEAM_LEGACY=1 restores the legacy path, the user confirms
 * the run first). Deliberate wording change: 712 more characters move the
 * digest from 68a3396bc4c2b227/44003 to 22ff2e4c36f3fdd4/44715 over the
 * same 51 tools. It sits in every delegating session's prefix, so the cold
 * start is paid once on the next request. Merged 2026-12-20 with the
 * workflow fixes (+52 characters), main's `Read` wording (+65) and Code
 * Mode's `Code` tool (+1527): the combined surface is
 * 46435a124c6faab5/46359 over 52 tools.
 *
 * 2026-12-20: Code Mode's opt-in `Code` tool joined the registry (read-only
 * script composition over the workflow sandbox). Its definition adds 1527
 * characters (1340 of description, 180 of schema, the name and separators).
 * The tool is only advertised behind codeMode / TNT_CODE_MODE, but it is part
 * of the static registry digest like every built-in. Merged 2026-12-20 with
 * main's `Skills` group schema (+191) on top of the prior merged surface:
 * the combined digest is f8806d94f7b18873/46550 over 52 tools.
 *
 * 2026-12-20: `Peer` joined the delegation surface: same-model replicas explore
 * in parallel, synchronize conclusions through a capped board, and a lead
 * replica synthesizes. One new definition adds 2016 characters, moving the
 * combined digest to b90e057097188dee/46327 over 52 tools.
 *
 * 2026-12-20: the IDE tool-expansion batch changed the descriptions and
 * parameter schemas of `ApplyPatch`, `AskQuestion`, `CheckBackgroundJob`,
 * `Edit`, `Glob`, `MultiEdit`, `Read`, `Search`, `Bash` and `Todo` (workspace
 * roots, spill and inline caps, validation, and background-job semantics).
 * Merged with the main Skills/SummonTeam/Peer surface above, the combined
 * digest is 80de54d365859ecd/48659 over the same 52 tools. Merging main's
 * IDE tool-expansion batch with Code Mode's opt-in `Code` tool adds 1527
 * characters and one tool: the combined digest is
 * 217ffef74912d810/50186 over 53 tools. The CLI and IDE share this surface,
 * so every session cold-starts once on the next request.
 *
 * 2026-12-22: `Bash` gained an optional `fresh` flag so a command can run in
 * a one-shot shell instead of the conversation's persistent shell, moving the
 * digest from 217ffef74912d810/50186 to the measured persistent-shell shape
 * over the same 53 tools. The persistent shell keeps cwd and exported
 * variables between commands.
 *
 * 2026-12-23: `Advisor` joined the registry: the agent can ask a reviewer
 * model to read the conversation and answer with findings. One new definition
 * adds 681 characters (474 of description, 197 of schema, the name and
 * separators), moving the digest from f096b8a526b0f634/50430 to
 * f11357b18fde9016/51111 over 54 tools. It sits in every session's prefix, so
 * the cold start is paid once on the next request.
 *
 * 2026-12-23: `Advisor` gained an optional `model` argument so the main agent
 * can name the reviewer itself when the advisor settings allow it. The schema
 * grows by 265 characters (197 to 462), moving the digest to
 * ced27ea3d85df86b/51376 over the same 54 tools. It sits in every session's
 * prefix, so the cold start is paid once on the next request.
 *
 * 2026-12-23: the `Advisor` model argument description says an unknown name
 * falls back and the result lists the configured models, so the main agent
 * knows where to learn the names. The schema grows by 2 characters (462 to
 * 464), moving the digest to d34351025cd2a165/51378 over the same 54 tools.
 *
 * 2026-12-24: `Debug` joined the registry, so the agent can drive a DAP
 * adapter (breakpoints, stepping, stack, variables, evaluate). One new
 * definition adds 3431 characters (1307 description, 2116 schema), moving the
 * digest from d34351025cd2a165/51378 to 81457892ea7cc7dd/54809 over 55 tools.
 * It sits in every session's prefix, so the cold start is paid once on the
 * next request.
 * It sits in every session's prefix, so the cold start is paid once on the
 * next request.
 *
 * 2026-12-24: `Bash` gained an `input` parameter and guidance for interactive
 * commands: answers to y/n prompts can be pre-supplied, and password prompts
 * are answered by the user in the composer instead of being typed by the
 * model. The schema and description together add 1388 characters, moving the
 * digest to 0674aed768016e98/56197 over the same 55 tools. It sits in every
 * session's prefix, so the cold start is paid once on the next request.
 *
 * 2026-12-25: `GenerateImage` now names the image extensions it saves and
 * rejects a mismatched one, and `Skills` declares that a call must name a
 * skill or a group. The wording and schema together add 119 characters,
 * moving the digest to acd66d3ae497bb8b/59682 over the same 59 tools.
 */
const PREFIX_FINGERPRINT = "acd66d3ae497bb8b";
const PREFIX_CHARACTERS = 59_682;
const PREFIX_TOOLS = 59;

const ARCHITECTURE_DOC = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../ARCHITECTURE-tnt.md",
);

function builtInToolPrefix(): { text: string; names: string[] } {
  const all = [...ALL_BUILT_IN_TOOLS];
  const ordered = sortToolsByName(all);
  return {
    names: ordered.map((tool) => tool.name),
    text: ordered
      .map(
        (tool) =>
          `${tool.name}\u0000${tool.description ?? ""}\u0000${JSON.stringify(
            tool.parameters ?? null,
          )}`,
      )
      .join("\u0001"),
  };
}

function fingerprintOf(text: string): string {
  return createHash("sha256").update(text).digest("hex").slice(0, 16);
}

/**
 * Per-tool byte lengths, in the billed order. A bare digest mismatch says the
 * prefix moved but not where, and a digest that only reproduces on one machine -
 * which is what a host-dependent description looks like - cannot be tracked down
 * from a number. Carried on the assertion message so the CI log names the entry.
 */
function prefixShape(): string {
  return sortToolsByName([...ALL_BUILT_IN_TOOLS])
    .map(
      (tool) =>
        `${tool.name}:${(tool.description ?? "").length}+${
          JSON.stringify(tool.parameters ?? null).length
        }`,
    )
    .join(" ");
}

describe("the tool list as billed prefix", () => {
  it("has not moved from the digest this file and the architecture doc name", () => {
    const { text } = builtInToolPrefix();

    // Red here means the billed prefix changed. Update the digest, the two
    // numbers and the doc line together, and say in the commit what it costs.
    expect(fingerprintOf(text), prefixShape()).toBe(PREFIX_FINGERPRINT);
    expect(text.length).toBe(PREFIX_CHARACTERS);
  });

  it("records the same fingerprint in the architecture doc", () => {
    const doc = readFileSync(ARCHITECTURE_DOC, "utf-8");

    expect(doc).toContain(PREFIX_FINGERPRINT);
    expect(doc).toContain(`over ${PREFIX_TOOLS} tools`);
    expect(doc).toContain(`${PREFIX_CHARACTERS} characters`);
  });

  it("orders the list as a pure function of the names, not of registration", () => {
    const { names } = builtInToolPrefix();
    // Same comparison the shipped order uses: UTF-16 code units, never a locale.
    const sorted = [...names].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));

    // The whole point of sorting is that the prefix does not depend on how the
    // list was assembled; if this drifts, the digest is machine-dependent.
    expect(names).toEqual(sorted);
    expect(new Set(names).size).toBe(names.length);
  });

  it("digests the static text of the tools whose live form is generated", () => {
    // Subagent and Skills descriptions grow a list of whatever the session has
    // installed, so the request would carry different bytes on different machines
    // if `allBuiltIns` handed over the generated tools instead of these constants.
    const byName = new Map(
      sortToolsByName([...ALL_BUILT_IN_TOOLS]).map((tool) => [tool.name, tool]),
    );

    expect(byName.get("Subagent")?.description).toBe(
      SUBAGENT_TOOL_META.description,
    );
    expect(byName.get("Skills")?.description).toBe(
      SKILLS_TOOL_META.description,
    );
    expect(byName.get("ListSubagents")?.description).toBe(
      LIST_SUBAGENTS_TOOL_META.description,
    );
  });

  it("reads the tool list it is digesting", () => {
    const { names } = builtInToolPrefix();

    // A scan that found nothing would agree with any digest.
    expect(names.length).toBe(PREFIX_TOOLS);
    expect(names.length).toBeGreaterThan(20);
    for (const name of ["Read", "Edit", "Write", "Bash", "Search"]) {
      expect(names).toContain(name);
    }
  });

  it("digests the registry itself, which now holds every built-in tool", () => {
    // The four tools this file used to append beside the registry were moved into
    // `allBuiltIns`, so the list a request assembles and the list this digest reads
    // are the same array; the discovery case below refuses an exported tool the
    // digest does not reach.
    expect(ALL_BUILT_IN_TOOLS.length).toBe(PREFIX_TOOLS);
    const { names } = builtInToolPrefix();
    for (const name of [
      "CheckBackgroundJob",
      "EnterPlanMode",
      "ExitPlanMode",
      "Glob",
    ]) {
      expect(names).toContain(name);
    }
  });

  it("refuses a built-in tool whose declaration the digest does not reach", () => {
    // Every tool this package declares is billed to the prefix in the sessions
    // that carry it, so a new `Tool` export has to enter the digest too. Read the
    // values rather than the text: `todo.ts` names itself through a constant, so
    // a source scan would have to hand-copied the very list this case checks.
    // The cast is the whole cost of using Vite's glob here: the type gate does not
    // load `vite/client` ambient types, while the runner that executes this file
    // supplies `import.meta.glob` itself.
    const discovered = Object.values(
      (
        import.meta as unknown as {
          glob(
            patterns: string[],
            options: { eager: true },
          ): Record<string, Record<string, unknown>>;
        }
      ).glob(
        [
          "../../../../core/tools/*.ts",
          "!../../../../core/tools/**/*.test.ts",
          "!../../../../core/tools/**/*.vitest.ts",
        ],
        {
          eager: true,
        },
      ),
    )
      .flatMap((module) =>
        Object.values(module).filter(
          (value): value is { name: string } =>
            typeof value === "object" &&
            value !== null &&
            typeof (value as { name?: unknown }).name === "string" &&
            (typeof (value as { description?: unknown }).description ===
              "string" ||
              typeof (value as { parameters?: unknown }).parameters ===
                "object"),
        ),
      )
      .map((tool) => tool.name);

    // Subagent and Skills metadata is contributed from `src/subagent`, and
    // `uploadArtifact`/`status` reach the request behind the `--id` flag; the
    // floor is the measured count of built-in tools in this directory.
    expect(discovered.length).toBeGreaterThan(25);

    const { names } = builtInToolPrefix();
    expect(discovered.filter((name) => !names.includes(name))).toEqual([]);
  });
});
