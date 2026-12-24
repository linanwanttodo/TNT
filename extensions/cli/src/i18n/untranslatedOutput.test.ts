import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

const src = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

/**
 * Everything outside this list is a refusal that a Chinese-speaking user meets in
 * English. Each entry is a file and the literal text it prints, not a line
 * number: translating one of these must never turn this guard red, and a line
 * that moved for an unrelated reason must not either.
 *
 * The list is a ratchet, not an approval. `src/commands/**` is already held to zero
 * by its own guard (`src/commands/outputCopy.test.ts`, "sends every console message
 * through the translation table"); the rest are the sites below, which nothing checked
 * before, and freezing them is what makes the next raw `console.error` a test failure
 * instead of folklore. Count them here rather than trusting a number written in prose -
 * the one that used to sit above said "25 sites" against the thirteen real ones.
 * Translating them changes copy users see, so that is the owner's call, not something
 * to do silently here.
 *
 * The rule the owner set on 2026-10-17: translate what a user is meant to read (errors,
 * hints, interaction copy) and leave pure diagnostics in English. What stays listed here
 * after a translation round is therefore two kinds - not yet translated, and deliberately
 * English (watcher, history and component logs). The list is the record of that split.
 */
const KNOWN_UNTRANSLATED_OUTPUT = [
  "platform/CLIPlatformClient.ts :: Error reading .env file at :",
  "platform/CLIPlatformClient.ts :: Error resolving FQSNs through API:",
  "startup/version.ts :: Warning: Could not read version from package.json",
  "ui/FileSearchUI.tsx :: FileSearchUI: Filtered to files",
  'ui/FileSearchUI.tsx :: FileSearchUI: Filtering files with "", total files in state:',
  // The @-attachment guard names the escape hatch in the message, because the
  // user has to know the name to turn it on.
  "ui/UserInput.tsx :: @ is outside the workspace; reading it requires TNT_ALLOW_ANY_ATTACHMENT_PATH=1",
  "ui/utils/historySplitting.ts :: Message splitting exceeded maximum iterations, stopping",
  "utils/inputHistory.ts :: Failed to load input history:",
  "utils/inputHistory.ts :: Failed to save input history:",
  // The whole user-facing validation surface, in English; translating it is the
  // owner's call like the rest of this list, and freezing it is what stops a
  // seventeenth string from arriving unnoticed.
  //
  // The `safeStdout`/`safeStderr` writers (`src/startup/init.ts`) are a third print
  // surface and were invisible to both scans until now. What is left here is what a
  // Chinese-speaking user is meant to leave alone: example command lines, whose flags
  // and arguments are tokens, and the `Error:` label that prefixes a hook's own reason.
  // Two rows that first appeared here have been translated - `index.ts`'s prompt refusal
  // with its "Usage examples:" label, and `flagValidator.ts`'s count-bearing summary - and
  // nine e2e cases assert the English wording of the former while staying green without a
  // locale pin, because the harness's child does not inherit this box's
  // `LANG=zh_CN.UTF-8` the way a bare `node dist/tnt.js` run does.
  //
  // Read a row as a site, not as printed text: an interpolation is stripped, so English
  // that lives *inside* one is hidden from the entry. `flagValidator.ts:348` reads
  // "Found validation errors." here but really prints "Found 3 validation errors.", and
  // `chat.ts:729` shows a bare "Error:" while the sentence sat in the `??` default. The
  // throw shape outside `src/commands/**` is counted by the ratchet below, which measures 138
  // raw sites there today. `flagValidator.ts:353` "Exiting due to validation errors".
  "commands/chat.ts :: Error:",
  'index.ts :: echo "hello" | tnt -p',
  'index.ts :: tnt -p "analyze the code in src/"',
  'index.ts :: tnt -p "please review my current git diff"',
  "index.ts :: tnt -p --agent .tnt/agents/review.md",
  "index.ts :: tnt -p --prompt .tnt/prompts/review.md",
  "index.ts :: tnt -p --resume",
  "acp/worker.ts :: Could not enter ACP session cwd :",
  "acp/worker.ts :: Invalid ACP session id:",
  "acp/worker.ts :: tnt --acp-worker requires --session-id",
  "index.ts :: tnt --acp does not accept a prompt argument",
  // Model-facing tool result, not composer copy: the `error` field tells the
  // model a job id is unknown in this session and points at available jobs.
  "tools/checkBackgroundJob.ts :: Error: job not found",
];

const SKIP_DIRS = new Set(["node_modules", "dist", "test-utils", "__mocks__"]);

function productionSources(dir: string): string[] {
  const found: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (path.relative(src, full) !== "commands") {
        found.push(...productionSources(full));
      }
    } else if (
      /\.(ts|tsx)$/.test(entry.name) &&
      !entry.name.includes(".test.")
    ) {
      found.push(full);
    }
  }
  return found;
}

/**
 * The offender key is `<file> :: <copy>` and the file part comes from
 * `path.relative`, which yields `acp\worker.ts` on Windows while every frozen row
 * was authored with `/`. Without this the same tree reports 17 "new" offenders on
 * `windows-latest` that exist on no other operating system, and the ratchet stops
 * measuring the code and starts measuring the platform. Both spellings are folded,
 * so the rule is checkable on any runner instead of only on the one that breaks.
 */
function normalizeSeparators(key: string): string {
  return key.split(/[/\\]/).join("/");
}

function offenderKey(file: string): string {
  return normalizeSeparators(path.relative(src, file));
}

/**
 * `commands/**` belongs to `src/commands/outputCopy.test.ts` for the shapes it owns, but
 * the `safeStdout`/`safeStderr` writers are used in that directory too, and no guard had
 * them at all, so this one walk covers the whole of `src`.
 */
function everyProductionSource(dir: string): string[] {
  const found: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      found.push(...everyProductionSource(full));
    } else if (
      /\.(ts|tsx)$/.test(entry.name) &&
      !entry.name.includes(".test.")
    ) {
      found.push(full);
    }
  }
  return found;
}

/** An escape sequence in a printed message is spacing, not copy. */
function copyOf(literal: string): string {
  return literal
    .replace(/\$\{[\s\S]*?\}/g, "")
    .replace(/\\[nrt]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

/**
 * The message is the first argument to `console.log`, `console.error` or
 * `console.warn`, which may sit on the next line and may be wrapped in a colour
 * call. Only its literal part is copy: an interpolation is a value.
 */
export function untranslatedOutput(): string[] {
  const offenders: string[] = [];

  for (const file of productionSources(src)) {
    const source = fs.readFileSync(file, "utf-8");
    for (const call of source.matchAll(
      /console\.(?:log|error|warn)\(\s*(?:chalk\.\w+\(\s*)?(["'`])([\s\S]{0,200}?)\1/g,
    )) {
      const literal = (call[2] ?? "")
        .replace(/\$\{[\s\S]*?\}/g, "")
        .replace(/\s+/g, " ")
        .trim();
      if (!/[A-Za-z]{4,}/.test(literal)) continue;
      offenders.push(`${offenderKey(file)} :: ${literal}`);
    }
    // A validation error's copy is the `message` field, not a console call, so the
    // scan above never saw it: sixteen `Error: ...` values in `config/flagValidator.ts`
    // reached the user in English while this guard stayed green.
    for (const call of source.matchAll(
      /(?:message|error):\s*(["'\`])([\s\S]{0,200}?)\1/g,
    )) {
      const literal = (call[2] ?? "")
        .replace(/\$\{[\s\S]*?\}/g, "")
        .replace(/\s+/g, " ")
        .trim();
      if (!literal.startsWith("Error: ")) continue;
      offenders.push(`${offenderKey(file)} :: ${literal}`);
    }
  }

  for (const file of everyProductionSource(src)) {
    const source = fs.readFileSync(file, "utf-8");
    for (const call of source.matchAll(
      /[^A-Za-z]safe(?:Stdout|Stderr)\(\s*(?:chalk\.\w+\(\s*)?(["'`])([\s\S]{0,300}?)\1/g,
    )) {
      const literal = copyOf(call[2] ?? "");
      if (!/[A-Za-z]{4,}/.test(literal)) continue;
      offenders.push(`${offenderKey(file)} :: ${literal}`);
    }
  }

  return [...new Set(offenders)].sort();
}

describe("the copy the rest of the CLI prints", () => {
  it("adds no raw English message outside the frozen list", () => {
    const offenders = untranslatedOutput();

    expect(
      offenders.filter(
        (offender) => !KNOWN_UNTRANSLATED_OUTPUT.includes(offender),
      ),
    ).toEqual([]);
  });

  it("keeps the frozen list down to the sites that still print", () => {
    const offenders = new Set(untranslatedOutput());

    expect(
      KNOWN_UNTRANSLATED_OUTPUT.filter((known) => !offenders.has(known)),
    ).toEqual([]);
  });

  it("writes its site keys with forward slashes on every platform", () => {
    // The Windows form, fed in directly: `path.sep` on this box is `/`, so the
    // branch that produced the 17 phantom offenders cannot be reached by running
    // the scan here. Folding both separators is what makes the rule checkable.
    expect(normalizeSeparators("acp\\worker.ts")).toBe("acp/worker.ts");
    expect(normalizeSeparators("commands\\chat.ts")).toBe("commands/chat.ts");
    expect(normalizeSeparators(path.join("tools", "x.ts"))).toBe("tools/x.ts");
  });
});

/**
 * Thrown copy outside `src/commands/**`. That directory is held to zero raw throws by
 * `src/commands/outputCopy.test.ts`, which lists every message there by text; the rest of
 * `src` holds far too many to freeze one row per string, so the ratchet here is a count per
 * top-level directory. Equality makes it self-flooring: a scan that broke would report an
 * empty object rather than a passing one, and translating a message lowers its directory's
 * number, which has to be edited down here in the same commit - the release form, not an
 * accident.
 *
 * Measured 2026-10-20 with the argument read by a paren counter rather than a lazy `);`:
 * 33 occurrences left, after the translation lane took this total down from 138. The two
 * sites the head-only rule could not see are in - the `?? "Failed to load assistant."`
 * default in `config/loader.ts` and the ternary arm of `Tool <name> not found` in
 * `services/MCPService.ts` - and both were translated in the commit that widened the scan.
 *
 * What is left is deliberate English under the owner's 2026-10-17 split, or structurally
 * blocked, and this list is the whole record of that:
 * - diagnostics: the `Error reading/list/searching` prefixes in `tools`, the
 *   `Failed to fetch diff/state: <status>` throws in the remote hooks, the storage and
 *   artifact `... failed ():` lines, `HTTP <status> from <url>`, `Client for <name> not
 *   available` / `Connection <name> not found` (internal state), and the five
 *   `Request aborted` markers in `utils/exponentialBackoff.ts`, which a test asserts by text;
 * - control flow that never reaches a reader: `Exiting due to validation errors`, and
 *   `Rule file not found`, which its own `catch` immediately re-throws as a read failure;
 * - the two `utils` wrappers, which stay English by measurement, not by blockage:
 *   `Request failed:` only wraps what the typed `AuthenticationRequiredError` /
 *   `ApiRequestError` let through, so it is shown wherever a caller prints a cause and has no
 *   single display point to translate at; the environment-install throw sits beside an
 *   identical `logger.error` and is a setup diagnostic. (`utils` still may not import the
 *   table - see `architecture.test.ts` - but moving these to call sites would be a structural
 *   rewrite for two prefixes);
 * - measured since: only `utils -> <group>` is constrained (except config/services/session/
 *   telemetry), so `subagent`, `permissions` and this types module took the import with the
 *   architecture guard green; `lsp` is the one leaf still uninspected.
 * A new raw throw still turns this red; translating one of the above lowers its number here.
 */
const RAW_THROWN_COPY_OUTSIDE_COMMANDS: Record<string, number> = {
  acp: 2,
  // agent is absent: the prompt helper modules moved to core/prompt and the
  // remaining agent/ code reports through t() or the shared collector.
  // 3, not 2: fetchModelIds now reports "every attempt failed" instead of
  // returning an empty list, so a refused key and a silent vendor differ.
  config: 3,
  // No `mcp` bucket: `mcp/marketplace.ts` moved to core with the plugin tree,
  // and the directory holds nothing else.
  // 1: meeting's remaining refusal for a member without a kernel; the
  // runner's refusals go through t().
  meeting: 1,
  // 10: the plugin enablement actions moved out of the web-UI services into
  // plugins/ with their raw throws; the marketplace paths still go through t().
  // 9, not 10: the plugin tree (marketplace, loader, install, enablement)
  // moved to core/plugins with its throws, leaving `managedWorktree.ts`.
  plugins: 9,
  // 5, not 6: `QuizService` moved to core/services/ with its "askQuestions needs
  // at least one question" refusal; what is left are the config-adjacent
  // refusals that were always here.
  services: 5,
  // 10: the session store's lease rewrite added two CONFLICT diagnostics
  // when another writer changed the transcript under a save, and the retention
  // option validation in `pruneSubagentSessions` added two more (developer
  // diagnostics); the other 6 are the existing session-store refusals.
  // 11: the store refuses a session whose visible history outgrew the size cap
  // instead of writing it without bound; the message is read by the operator.
  // 17: branching the session tree added the checkout refusals (no such entry,
  // transcript gone, changed on disk under the switch, flat file to convert).
  // The composer shows the localized refusal the caller derives from the code.
  session: 17,
  // 1: a queued team member dispatch refuses to park on the FIFO after its
  // lead was cancelled; the rejection is read by the failure recorder.
  // 2: one queued team member dispatch refuses to park on the FIFO after its
  // lead was cancelled, plus `createBudgetTracker` rejects non-positive budget
  // options.
  subagent: 2,
  // 89, not 15: the IDE tool-expansion batch added raw validation and
  // worktree/semantic throws across tools; these are read by the model, not
  // by the composer. Retains `AskQuestion`'s new `questions` array field
  // validation (up from 6 to 15 before this batch).
  // 90: the IDE tool-expansion batch plus Code Mode's empty-script refusal.
  // 90, not 91: `listFiles` moved to core/tools/ with its refusal of a path
  // outside the workspace, leaving the workspace writer's symlink refusal and
  // the rest of the tool throws counted here.
  // 54, not 90: the file and retrieval tools (`Read`, `Fetch`, `ViewDiff`,
  // `Browser`, `Computer`, `ImportGraph` and their helpers) moved to core with
  // the 36 messages they throw; the counted directories only see what is left.
  tools: 54,
  // 11, not 8: the gemini keypress port added three internal invariant
  // throws (TextBuffer, KeypressContext, keyBindings) read by developers,
  // not composer copy. 12: formatMessageWithFiles refuses an image whose
  // attachment reference vanished between selection and send; the catch
  // turns it into the inline "Image not attached" note. 13: compaction
  // cancellation throws its own internal abort error.
  ui: 13,
  // 12: the public URL guard's six refusal throws moved to
  // core/util/publicHttpUrl.ts with the guard itself; the two retry-wait
  // abort gates in exponentialBackoff.ts raise internal "Request aborted"
  // errors like the rest of that module, which tests assert by text; utils
  // still may not import the table.
  // 8: the four remaining refusals in utils/urlGuard.ts (an unset or invalid
  // TNT_WEB_SEARCH_URL, a non-HTTP(S) scheme, a host off the allowlist) moved
  // to core/util/urlGuard.ts with the module, so this scan no longer sees them.
  utils: 8,
  // 3: generated team-script guards in `workflow/teamScript.ts` (missing
  // lead, empty plan and every-member-failed messages).
  workflow: 3,
};

/**
 * The argument list of every `throw new …Error(`, read with a paren counter rather than a
 * lazy `);`: a lazy match stops at the first `)` inside the expression, which is how English
 * sitting in `errors.map(…).join("\n") ?? "Failed to load assistant."` stayed invisible.
 * A quoted run is skipped as a unit, so a `)` inside a message string cannot unbalance it.
 */
function throwArguments(source: string): string[] {
  const args: string[] = [];

  for (const call of source.matchAll(/throw new (?:[A-Za-z]*Error)\(/g)) {
    let depth = 1;
    let quote: string | null = null;
    let out = "";

    for (let i = (call.index ?? 0) + call[0].length; i < source.length; i++) {
      const ch = source[i];
      if (quote) {
        out += ch;
        if (ch === "\\") {
          out += source[i + 1] ?? "";
          i++;
        } else if (ch === quote) {
          quote = null;
        }
        continue;
      }
      if (ch === '"' || ch === "'" || ch === "`") {
        quote = ch;
        out += ch;
        continue;
      }
      if (ch === "(") depth++;
      if (ch === ")") {
        depth--;
        if (depth === 0) break;
      }
      out += ch;
    }

    args.push(out);
  }

  return args;
}

function thrownCopyCountByDirectory(): Record<string, number> {
  const counts: Record<string, number> = {};

  for (const file of everyProductionSource(src)) {
    const relative = path.relative(src, file);
    if (relative.startsWith("commands" + path.sep)) continue;
    const bucket = relative.includes(path.sep)
      ? relative.split(path.sep)[0]
      : "(src root)";

    for (const arg of throwArguments(fs.readFileSync(file, "utf-8"))) {
      const head = arg.trim();
      const quote = head[0];
      // `t("…")` is already translated, and a re-thrown error is not copy.
      if (quote === "t" && head[1] === "(") continue;
      if (quote === '"' || quote === "'" || quote === "`") {
        const literal = head
          .slice(1, head.indexOf(quote, 1))
          .replace(/\$\{[^{}]*\}/g, "")
          .replace(/\s+/g, " ")
          .trim();
        if (/[A-Za-z]{4,}/.test(literal)) {
          counts[bucket] = (counts[bucket] ?? 0) + 1;
        }
        continue;
      }
      // English deeper in the same argument: a `??` / `||` fallback or a ternary branch. Two
      // words is the floor, so a code, a flag or a single token in quotes does not count.
      for (const inner of arg.matchAll(
        /(?:\?\?|\|\||:)\s*(["'`])([\s\S]{1,200}?)\1/g,
      )) {
        const literal = (inner[2] ?? "")
          .replace(/\$\{[^{}]*\}/g, "")
          .replace(/\s+/g, " ")
          .trim();
        if (!/(?:[A-Za-z]{2,}[\s,.'/:;()-]+){2,}/.test(literal)) continue;
        counts[bucket] = (counts[bucket] ?? 0) + 1;
      }
    }
  }

  return counts;
}

describe("the copy the rest of the CLI throws", () => {
  it("adds no raw thrown message outside the counted directories", () => {
    expect(thrownCopyCountByDirectory()).toEqual(
      RAW_THROWN_COPY_OUTSIDE_COMMANDS,
    );
  });
});
