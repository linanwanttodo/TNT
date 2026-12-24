import type { SystemMessageSection } from "core/prompt/systemMessage.js";

import {
  excerptOf,
  needleIndex,
  normalize,
  type ConceptGroup,
  type Failure,
  type RuleSourceCategory,
  type RuleSourceLike,
  type AuditProducts,
  sectionText,
} from "./assert.js";

function categoryFor(
  source: RuleSourceLike,
  categories: readonly RuleSourceCategory[],
): RuleSourceCategory | undefined {
  return categories.find((category) => category.pattern.test(source.id));
}

/**
 * The order RULES_PREAMBLE promises and the order the loader produces, checked
 * against one another rather than each in isolation. A category the preamble
 * never mentions may not appear before a category it does.
 */
export function assertRuleSourceOrder(
  sources: readonly RuleSourceLike[],
  preamble: string,
  categories: readonly RuleSourceCategory[],
): Failure[] {
  const failures: Failure[] = [];
  const flat = normalize(preamble);
  const observed: { id: string; at: number }[] = [];

  for (const [index, source] of sources.entries()) {
    const category = categoryFor(source, categories);
    if (category === undefined) {
      failures.push({
        id: "rules-preamble-matches-loader",
        kind: "source-kind",
        section: "userRules",
        detail: `rule source "${source.id}" matches no category the preamble can describe`,
        hint: "Add the source to a category in promptAudit/clauses.ts and to RULES_PREAMBLE.",
      });
      continue;
    }
    observed.push({ id: category.id, at: index });
    if (category.preamble === undefined) continue;
    const declared = needleIndex(flat, category.preamble);
    if (declared < 0) {
      failures.push({
        id: "rules-preamble-matches-loader",
        kind: "preamble-missing",
        section: "userRules",
        detail: `RULES_PREAMBLE never names the "${category.preamble}" source the loader emitted`,
        hint: "Declare every loaded source in RULES_PREAMBLE so the model knows the load order.",
      });
    }
  }

  const actualIds: string[] = [];
  for (const entry of observed) {
    if (actualIds[actualIds.length - 1] !== entry.id) actualIds.push(entry.id);
  }
  const present = new Set(actualIds);
  const expected = categories.filter((category) => present.has(category.id));
  const expectedIds = expected.map((category) => category.id);
  for (const [index, id] of actualIds.entries()) {
    if (id !== expectedIds[index]) {
      failures.push({
        id: "rules-preamble-matches-loader",
        kind: "source-order",
        section: "userRules",
        detail: `loader emitted ${actualIds.join(" -> ")}; the declared order is ${expectedIds.join(" -> ")}`,
        hint: "The loader order and RULES_PREAMBLE are one contract; change both or neither.",
      });
      break;
    }
  }

  let cursor = -1;
  for (const category of expected) {
    if (category.preamble === undefined) continue;
    const at = needleIndex(flat, category.preamble);
    if (at < cursor) {
      failures.push({
        id: "rules-preamble-matches-loader",
        kind: "preamble-order",
        section: "userRules",
        detail: `RULES_PREAMBLE names "${category.preamble}" out of the order the loader uses`,
        hint: "Match the sentence to collectSharedRuleSources, not the other way round.",
      });
      break;
    }
    cursor = at;
  }

  return failures;
}

/**
 * The registry's contract is that a built section announces the id it was
 * defined under, because the change report addresses sections by that name.
 */
export function assertSectionIdSpace(
  sections: readonly SystemMessageSection[],
  registryIds: readonly string[],
  markerNames: readonly string[],
): Failure[] {
  const failures: Failure[] = [];
  for (const section of sections) {
    const owned =
      section.name === "base" ||
      registryIds.includes(section.name) ||
      registryIds.some((id) => section.name.startsWith(`${id}:`));
    if (!owned) {
      failures.push({
        id: "section-id-space",
        kind: "section-id",
        section: section.name,
        detail: `section "${section.name}" belongs to no registry id, so a change to it has no name in the report`,
        hint: "Name a built section after its registry id, or as ${id}:<suffix>.",
      });
    }
  }
  for (const id of registryIds) {
    if (id === "base") continue;
    if (!markerNames.includes(id)) {
      failures.push({
        id: "section-id-space",
        kind: "marker-missing",
        section: id,
        detail: `no SYSTEM_SECTION_MARKERS entry for registry id "${id}"; the prefix cannot be split back into it`,
        hint: "Add the marker next to the section text and keep both in step.",
      });
    }
  }
  return failures;
}

const RESIDUE_PATTERNS: readonly { pattern: RegExp; label: string }[] = [
  { pattern: /\{\{/, label: "{{" },
  { pattern: /\}\}/, label: "}}" },
  { pattern: /<context name="">/, label: '<context name="">' },
  { pattern: /\n{3,}/, label: "three or more newlines" },
];

/**
 * Template residue is billed on every session, so it is caught here rather than
 * read by a reviewer. The base section is exempt from the newline pattern: its
 * bytes are frozen by the fingerprint suite, and the one paragraph break the
 * memory clause adds there is part of that frozen text.
 */
export function assertNoTemplateResidue(
  sections: readonly SystemMessageSection[],
): Failure[] {
  const failures: Failure[] = [];
  for (const section of sections) {
    for (const { pattern, label } of RESIDUE_PATTERNS) {
      if (label === "three or more newlines" && section.name === "base") {
        continue;
      }
      const match = pattern.exec(section.text);
      if (!match) continue;
      failures.push({
        id: "no-template-residue",
        kind: "residue",
        section: section.name,
        detail: `template residue found: ${label}`,
        excerpt: excerptOf(
          section.text.slice(Math.max(0, match.index - 60), match.index + 120),
        ),
        hint: "Prompt text is billed on every session; remove the leftover before shipping it.",
      });
    }
  }
  return failures;
}

const CJK =
  /[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uac00-\ud7af\uff00-\uffef]/;

/**
 * The prompt is English; a user-facing string in CJK belongs in `t()`, not in
 * the cached prefix. User rule text is the user's own and is not checked.
 */
export function assertPromptIsEnglish(
  sections: readonly SystemMessageSection[],
  names: readonly string[] = [
    "base",
    "planMode",
    "promptProfile",
    "headless",
    "jsonOutput",
  ],
): Failure[] {
  const failures: Failure[] = [];
  for (const section of sections) {
    if (!names.includes(section.name)) continue;
    const match = CJK.exec(section.text);
    if (!match) continue;
    const at = match.index;
    failures.push({
      id: "prompt-is-english",
      kind: "language",
      section: section.name,
      detail: `CJK text in the English prompt: "${match[0]}"`,
      excerpt: excerptOf(section.text.slice(Math.max(0, at - 60), at + 120)),
      hint: "UI copy goes through i18n; the shared prompt stays English.",
    });
  }
  return failures;
}

/**
 * Two sections defining the same rule is how the prompt drifted before: the
 * copy that is edited later wins, and nobody notices the other one is stale.
 */
export function assertNoDuplicateDefinitions(
  sections: readonly SystemMessageSection[],
  groups: readonly ConceptGroup[],
): Failure[] {
  const failures: Failure[] = [];
  for (const group of groups) {
    const holders = sections
      .filter((section) => {
        const flat = normalize(section.text);
        return group.needles.some((needle) => needleIndex(flat, needle) >= 0);
      })
      .map((section) => section.name);
    if (holders.length > 1) {
      failures.push({
        id: "no-duplicate-definition",
        kind: "duplicate",
        section: holders.join(", "),
        detail: `the same rule is defined in ${holders.length} sections (${holders.join(", ")})`,
        hint: group.why,
      });
    }
  }
  return failures;
}

/**
 * A tool the prompt tells the model to call must exist under that name. This is
 * the forward half of the coupling: the base text names `Skills`, so the built-in
 * catalog must carry it and the tools message must describe it.
 */
export function assertPromptToolCoupling(
  products: AuditProducts,
  toolNames: readonly string[],
  mentioned: readonly string[],
  toolsMessage: string,
): Failure[] {
  const failures: Failure[] = [];
  const base = normalize(sectionText(products, "base") ?? "");
  const tools = normalize(toolsMessage);
  for (const name of mentioned) {
    if (needleIndex(base, `${name} tool`) < 0) {
      failures.push({
        id: "skills-tool-coupling",
        kind: "tool",
        section: "base",
        detail: `the base text no longer names "${name} tool"; update the coupling table with it`,
        hint: "Either restore the mention or drop the entry in promptAudit/clauses.ts.",
      });
      continue;
    }
    if (!toolNames.includes(name)) {
      failures.push({
        id: "skills-tool-coupling",
        kind: "tool",
        section: "base",
        detail: `the base text names the ${name} tool but the tool catalog does not carry it`,
        hint: "A prompt may only name a tool the request can actually offer.",
      });
    }
    if (needleIndex(tools, name) < 0) {
      failures.push({
        id: "skills-tool-coupling",
        kind: "tool",
        section: "tools",
        detail: `the tools message does not define ${name} although the prompt tells the model to call it`,
        hint: "Keep the base text and generateToolsSystemMessage's input in step.",
      });
    }
  }
  return failures;
}
