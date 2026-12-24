import type { SystemMessageSection } from "core/prompt/systemMessage.js";

/**
 * The semantic half of the prefix guard. The fingerprint suite answers "did the
 * bytes move"; this one answers "does the prompt still say the thing the code
 * relies on, and does it say it only where it belongs". Every check here is a
 * pure function over the assembled sections: nothing reads a clock, a machine
 * or a source file, so a failure names the clause that broke instead of a
 * whole-prefix digest.
 *
 * Matching never compares a full sentence. A clause is an anchor (the section
 * heading), a set of keywords that cannot be reworded away, and the order those
 * keywords must keep. That is what catches the "one layer fell out of the
 * precedence chain" class of bug that a `toContain` on the old wording cannot.
 */

export interface AuditContext {
  readonly memoryEnabled: boolean;
  readonly headless: boolean;
  readonly format?: "json" | "stream-json";
  readonly mode: string;
  readonly profile?: "default" | "plan" | "debug" | "review";
  readonly toolNames: readonly string[];
}

export interface AuditProducts {
  readonly sections: readonly SystemMessageSection[];
}

export type ClauseSection =
  | "base"
  | "planMode"
  | "promptProfile"
  | "headless"
  | "jsonOutput"
  | "userRules"
  | "environment";

export interface ClauseAssertion {
  readonly id: string;
  readonly section: ClauseSection;
  readonly anchor: string;
  readonly ordered?: readonly string[];
  readonly required?: readonly string[];
  readonly forbidden?: readonly string[];
  readonly after?: string;
  readonly why: string;
  readonly regressions?: readonly string[];
  readonly priority: "p0" | "p1";
}

export interface CapabilityGate {
  readonly id: string;
  readonly when: (context: AuditContext) => boolean;
  readonly scope?: readonly string[];
  readonly require?: readonly string[];
  readonly forbid?: readonly string[];
  readonly requireSections?: readonly string[];
  readonly forbidSections?: readonly string[];
  readonly why: string;
  readonly regressions?: readonly string[];
  readonly priority: "p0" | "p1";
}

export interface ConceptGroup {
  readonly id: string;
  readonly why: string;
  readonly needles: readonly string[];
}

export interface RuleSourceCategory {
  readonly id: string;
  readonly pattern: RegExp;
  readonly preamble?: string;
}

export interface RuleSourceLike {
  readonly id: string;
}

export type FailureKind =
  | "section-missing"
  | "anchor-missing"
  | "missing-ordered"
  | "out-of-order"
  | "missing-required"
  | "forbidden-present"
  | "section-order"
  | "gate"
  | "section-id"
  | "marker-missing"
  | "residue"
  | "language"
  | "duplicate"
  | "source-order"
  | "source-kind"
  | "preamble-order"
  | "preamble-missing"
  | "tool";

export interface Failure {
  readonly id: string;
  readonly kind: FailureKind;
  readonly section: string;
  readonly detail: string;
  readonly excerpt?: string;
  readonly hint?: string;
}

const REWRITE_HINT =
  "If the rewording is intentional, update extensions/cli/src/agent/promptAudit/clauses.ts and the prefix changelog in extensions/cli/ARCHITECTURE-tnt.md in the same change.";

/** Lowercases and flattens formatting so a line break or a backtick is not a failure. */
export function normalize(text: string): string {
  return text.replace(/[`_*]/g, "").toLowerCase().replace(/\s+/g, " ").trim();
}

const SHORT_NEEDLE = 6;

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/**
 * Finds a keyword from `from` on. Short keywords are matched on word boundaries
 * so "IME" does not pass on "sometimes" and a two-letter tool name does not
 * match the middle of a word.
 */
export function needleIndex(
  haystack: string,
  needle: string,
  from = 0,
): number {
  const target = normalize(needle);
  if (target === "") return -1;
  const tail = haystack.slice(from);
  if (target.length >= SHORT_NEEDLE) {
    const at = tail.indexOf(target);
    return at < 0 ? -1 : at + from;
  }
  const pattern = new RegExp(
    `(?:^|[^a-z0-9])(${escapeRegExp(target)})(?:$|[^a-z0-9])`,
  );
  const match = pattern.exec(tail);
  if (!match) return -1;
  return from + match.index + match[0].indexOf(match[1]);
}

export function excerptOf(text: string): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > 260 ? `${flat.slice(0, 257)}...` : flat;
}

/** The closest clause to a missing keyword, so the failure says what it read. */
export function closestPhrase(
  block: string,
  needle: string,
): string | undefined {
  const wanted = new Set(
    normalize(needle)
      .split(/[^a-z0-9']+/)
      .filter((token) => token.length > 2),
  );
  if (wanted.size === 0) return undefined;
  let best: { score: number; phrase: string } | undefined;
  for (const raw of normalize(block).split(/[.;]/)) {
    const phrase = raw.trim();
    if (phrase.length === 0) continue;
    const tokens = new Set(phrase.split(/[^a-z0-9']+/));
    let score = 0;
    for (const token of wanted) if (tokens.has(token)) score += 1;
    if (score > 0 && (best === undefined || score > best.score)) {
      best = { score, phrase };
    }
  }
  if (best === undefined) return undefined;
  return best.phrase.length > 120
    ? `${best.phrase.slice(0, 117)}...`
    : best.phrase;
}

export function sectionText(
  products: AuditProducts,
  name: string,
): string | undefined {
  return products.sections.find((section) => section.name === name)?.text;
}

/**
 * The clause scope: the section text from its heading to the next heading. A
 * keyword asserted for one clause must not be satisfied by a neighbouring one.
 */
export function anchorBlock(
  section: string,
  anchor: string,
): string | undefined {
  const at = section.toLowerCase().indexOf(anchor.toLowerCase());
  if (at < 0) return undefined;
  const rest = section.slice(at + anchor.length);
  const nextHeading = rest.search(/\n#{1,2} /);
  return anchor + (nextHeading < 0 ? rest : rest.slice(0, nextHeading));
}

export function formatFailure(failure: Failure): string {
  const lines = [
    `[${failure.id}] section=${failure.section}`,
    `  ${failure.detail}`,
  ];
  if (failure.excerpt) lines.push(`  section excerpt: "${failure.excerpt}"`);
  if (failure.hint) lines.push(`  hint: ${failure.hint}`);
  return lines.join("\n");
}

export function formatFailures(failures: readonly Failure[]): string {
  return failures.map(formatFailure).join("\n\n");
}

export function assertClause(
  clause: ClauseAssertion,
  products: AuditProducts,
): Failure[] {
  const failures: Failure[] = [];
  const text = sectionText(products, clause.section);
  if (text === undefined) {
    return [
      {
        id: clause.id,
        kind: "section-missing",
        section: clause.section,
        detail: `the ${clause.section} section is missing, so "${clause.anchor}" cannot be checked`,
        hint: REWRITE_HINT,
      },
    ];
  }

  const block = anchorBlock(text, clause.anchor);
  if (block === undefined) {
    return [
      {
        id: clause.id,
        kind: "anchor-missing",
        section: clause.section,
        detail: `missing anchor: "${clause.anchor}"`,
        excerpt: excerptOf(text),
        hint: REWRITE_HINT,
      },
    ];
  }
  const flat = normalize(block);

  if (clause.after !== undefined) {
    const names = products.sections.map((section) => section.name);
    const own = names.indexOf(clause.section);
    const other = names.indexOf(clause.after);
    if (other < 0) {
      failures.push({
        id: clause.id,
        kind: "section-order",
        section: clause.section,
        detail: `expected a ${clause.after} section for this clause to follow`,
        hint: REWRITE_HINT,
      });
    } else if (own <= other) {
      failures.push({
        id: clause.id,
        kind: "section-order",
        section: clause.section,
        detail: `${clause.section} must come after ${clause.after}; it came first`,
        hint: "The later section is what overrides the earlier one; keep that order.",
      });
    }
  }

  let cursor = 0;
  for (const needle of clause.ordered ?? []) {
    const at = needleIndex(flat, needle, cursor);
    if (at < 0) {
      const anywhere = needleIndex(flat, needle);
      if (anywhere >= 0) {
        failures.push({
          id: clause.id,
          kind: "out-of-order",
          section: clause.section,
          detail: `out-of-order keyword: "${needle}" appears before an earlier one in the chain`,
          excerpt: excerptOf(block),
          hint: "The sentence order is the precedence order; rewriting must keep it.",
        });
        cursor = anywhere + needle.length;
        continue;
      }
      const instead = closestPhrase(block, needle);
      failures.push({
        id: clause.id,
        kind: "missing-ordered",
        section: clause.section,
        detail: `missing ordered keyword: "${needle}"${
          instead ? `\n  found instead: "${instead}"` : ""
        }`,
        excerpt: excerptOf(block),
        hint: REWRITE_HINT,
      });
      continue;
    }
    cursor = at + needle.length;
  }

  for (const needle of clause.required ?? []) {
    if (needleIndex(flat, needle) < 0) {
      const instead = closestPhrase(block, needle);
      failures.push({
        id: clause.id,
        kind: "missing-required",
        section: clause.section,
        detail: `missing keyword: "${needle}"${
          instead ? `\n  found instead: "${instead}"` : ""
        }`,
        excerpt: excerptOf(block),
        hint: REWRITE_HINT,
      });
    }
  }

  for (const needle of clause.forbidden ?? []) {
    const at = needleIndex(flat, needle);
    if (at >= 0) {
      failures.push({
        id: clause.id,
        kind: "forbidden-present",
        section: clause.section,
        detail: `forbidden keyword present: "${needle}"`,
        excerpt: excerptOf(block.slice(Math.max(0, at - 80), at + 160)),
        hint: clause.why,
      });
    }
  }

  return failures;
}

function fullText(products: AuditProducts): string {
  return normalize(products.sections.map((section) => section.text).join(""));
}

export function assertGate(
  gate: CapabilityGate,
  products: AuditProducts,
  context: AuditContext,
): Failure[] {
  if (!gate.when(context)) return [];
  const failures: Failure[] = [];
  const text =
    gate.scope === undefined
      ? fullText(products)
      : normalize(
          products.sections
            .filter((section) => gate.scope!.includes(section.name))
            .map((section) => section.text)
            .join(""),
        );
  const names = products.sections.map((section) => section.name);

  for (const needle of gate.require ?? []) {
    if (needleIndex(text, needle) < 0) {
      failures.push({
        id: gate.id,
        kind: "gate",
        section: "all",
        detail: `missing keyword while the gate is on: "${needle}"`,
        hint: gate.why,
      });
    }
  }
  for (const needle of gate.forbid ?? []) {
    const at = needleIndex(text, needle);
    if (at >= 0) {
      failures.push({
        id: gate.id,
        kind: "gate",
        section: "all",
        detail: `forbidden keyword present while the gate is on: "${needle}"`,
        excerpt: excerptOf(text.slice(Math.max(0, at - 80), at + 160)),
        hint: gate.why,
      });
    }
  }
  for (const name of gate.requireSections ?? []) {
    if (!names.includes(name)) {
      failures.push({
        id: gate.id,
        kind: "gate",
        section: name,
        detail: `required section missing while the gate is on: ${name}`,
        hint: gate.why,
      });
    }
  }
  for (const name of gate.forbidSections ?? []) {
    if (names.includes(name)) {
      failures.push({
        id: gate.id,
        kind: "gate",
        section: name,
        detail: `forbidden section present while the gate is on: ${name}`,
        hint: gate.why,
      });
    }
  }
  return failures;
}
