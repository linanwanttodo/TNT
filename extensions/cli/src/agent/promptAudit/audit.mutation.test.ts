import {
  basePromptText,
  buildSystemMessageSections,
} from "core/prompt/systemMessage.js";
import { describe, expect, it } from "vitest";

import {
  assertClause,
  assertGate,
  formatFailures,
  type AuditContext,
  type AuditProducts,
} from "./assert.js";
import { CLAUSES, CONCEPT_GROUPS, RULE_SOURCE_CATEGORIES } from "./clauses.js";
import { GATES } from "./gates.js";
import {
  assertNoDuplicateDefinitions,
  assertNoTemplateResidue,
  assertPromptIsEnglish,
  assertPromptToolCoupling,
  assertRuleSourceOrder,
  assertSectionIdSpace,
} from "./structure.js";

/**
 * A counterexample for every assertion: break the prompt on purpose and check
 * that the row which owns the rule goes red. An assertion nobody has seen fail
 * is a comment with a cost.
 *
 * These break the product, not the source tree, so the record is repeatable in
 * CI. The release check still runs one real red/green pass against the prompt
 * text, recorded in the handoff report.
 */
const ENVIRONMENT_TEXT =
  "\nWorking directory: /tmp/tnt-prompt-audit\nPlatform: linux\nToday's date: 2026-01-01\nModel: audit-model\nHostname: audit-host\nLocal time: 00:00 (UTC+00:00)\nBattery: 50% (discharging)";

const DEFAULT_CONTEXT: AuditContext = {
  memoryEnabled: true,
  headless: false,
  mode: "default",
  toolNames: ["Skills", "Bash", "Read"],
};

function productsFor(context: AuditContext): AuditProducts {
  return {
    sections: buildSystemMessageSections({
      mode: context.mode,
      format: context.format,
      headless: context.headless,
      profile: context.profile,
      baseText: basePromptText(context.memoryEnabled),
      environmentText: ENVIRONMENT_TEXT,
      ruleSources: [],
    }),
  };
}

function withSectionText(
  products: AuditProducts,
  name: string,
  edit: (text: string) => string,
): AuditProducts {
  return {
    sections: products.sections.map((section) =>
      section.name === name
        ? { ...section, text: edit(section.text) }
        : section,
    ),
  };
}

function dropPhrase(needle: string): (text: string) => string {
  return (text) => text.replaceAll(new RegExp(needle, "gi"), "REWORDED");
}

function contextForClause(section: string): AuditContext {
  if (section === "planMode") return { ...DEFAULT_CONTEXT, mode: "plan" };
  if (section === "headless") return { ...DEFAULT_CONTEXT, headless: true };
  return DEFAULT_CONTEXT;
}

describe("every clause row has a counterexample", () => {
  it("covers all clause rows", () => {
    expect(CLAUSES.length).toBeGreaterThanOrEqual(9);
  });

  for (const clause of CLAUSES) {
    it(`${clause.id} fails when its wording is broken`, () => {
      const context = contextForClause(clause.section);
      const keyword = clause.ordered?.[0] ?? clause.required?.[0];
      expect(keyword, `${clause.id} has no keyword to break`).toBeDefined();

      const broken = withSectionText(
        productsFor(context),
        clause.section,
        dropPhrase(keyword!),
      );
      const failures = assertClause(clause, broken);
      expect(failures.length).toBeGreaterThan(0);
      expect(failures.every((failure) => failure.id === clause.id)).toBe(true);
      const message = formatFailures(failures);
      expect(message).toContain(clause.id);
      expect(message).toContain(clause.section);
      expect(message).toContain("section excerpt");
    });
  }

  it("conflict-precedence names the missing layer, not just the section", () => {
    const clause = CLAUSES.find((entry) => entry.id === "conflict-precedence")!;
    const broken = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      dropPhrase("latest direct instruction"),
    );
    const message = formatFailures(assertClause(clause, broken));
    expect(message).toContain(
      'missing ordered keyword: "latest direct instruction"',
    );
    expect(message).toContain("found instead");
  });

  it("conflict-precedence fails when the chain is reordered", () => {
    const clause = CLAUSES.find((entry) => entry.id === "conflict-precedence")!;
    const broken = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      (text) =>
        text
          .replace("safety and per-action approval", "SWAP-A")
          .replace("then brevity", "then safety and per-action approval")
          .replace("SWAP-A", "brevity"),
    );
    const failures = assertClause(clause, broken);
    expect(failures.map((failure) => failure.kind)).toContain("out-of-order");
  });

  it("a missing anchor is its own failure", () => {
    const clause = CLAUSES.find(
      (entry) => entry.id === "verification-evidence",
    )!;
    const broken = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      (text) => text.replace("# Verification and evidence", "# Assurance"),
    );
    const failures = assertClause(clause, broken);
    expect(failures.map((failure) => failure.kind)).toContain("anchor-missing");
  });

  it("language-follows-user fails when a locale setting is introduced", () => {
    const clause = CLAUSES.find(
      (entry) => entry.id === "language-follows-user",
    )!;
    const broken = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      (text) =>
        text.replace(
          "Use the user's language",
          "Use the language set by the locale",
        ),
    );
    const failures = assertClause(clause, broken);
    const kinds = failures.map((failure) => failure.kind);
    expect(kinds).toContain("forbidden-present");
    expect(kinds).toContain("missing-required");
  });
});

describe("every switch gate has a counterexample", () => {
  const cases: readonly {
    id: string;
    context: AuditContext;
    products: AuditProducts;
    edit?: (products: AuditProducts) => AuditProducts;
  }[] = [
    {
      id: "memory-clause-iff-enabled",
      context: DEFAULT_CONTEXT,
      products: productsFor({ ...DEFAULT_CONTEXT, memoryEnabled: false }),
    },
    {
      id: "memory-clause-iff-enabled",
      context: DEFAULT_CONTEXT,
      products: productsFor(DEFAULT_CONTEXT),
      edit: (products) =>
        withSectionText(products, "base", dropPhrase("equivalent line")),
    },
    {
      id: "memory-clause-hidden-when-off",
      context: { ...DEFAULT_CONTEXT, memoryEnabled: false },
      products: productsFor(DEFAULT_CONTEXT),
    },
    {
      id: "headless-section-only-headless",
      context: { ...DEFAULT_CONTEXT, headless: true },
      products: productsFor(DEFAULT_CONTEXT),
    },
    {
      id: "headless-section-absent-interactively",
      context: DEFAULT_CONTEXT,
      products: productsFor({ ...DEFAULT_CONTEXT, headless: true }),
    },
    {
      id: "plan-mode-owns-plan-section",
      context: { ...DEFAULT_CONTEXT, mode: "plan" },
      products: productsFor(DEFAULT_CONTEXT),
    },
    {
      id: "plan-section-absent-outside-plan",
      context: DEFAULT_CONTEXT,
      products: productsFor({ ...DEFAULT_CONTEXT, mode: "plan" }),
    },
    {
      id: "profile-section-only-when-selected",
      context: { ...DEFAULT_CONTEXT, profile: "debug" },
      products: productsFor(DEFAULT_CONTEXT),
    },
    {
      id: "profile-section-absent-by-default",
      context: DEFAULT_CONTEXT,
      products: productsFor({ ...DEFAULT_CONTEXT, profile: "debug" }),
    },
    {
      id: "json-output-only-when-json",
      context: { ...DEFAULT_CONTEXT, format: "json" },
      products: productsFor(DEFAULT_CONTEXT),
    },
    {
      id: "json-output-absent-otherwise",
      context: DEFAULT_CONTEXT,
      products: productsFor({ ...DEFAULT_CONTEXT, format: "json" }),
    },
  ];

  it("covers every gate", () => {
    for (const gate of GATES) {
      expect(cases.some((entry) => entry.id === gate.id)).toBe(true);
    }
  });

  for (const entry of cases) {
    it(`${entry.id} fails when the switch and the prompt disagree`, () => {
      const gate = GATES.find((candidate) => candidate.id === entry.id)!;
      expect(gate.when(entry.context)).toBe(true);
      const products = entry.edit ? entry.edit(entry.products) : entry.products;
      const failures = assertGate(gate, products, entry.context);
      expect(failures.length).toBeGreaterThan(0);
      expect(failures.every((failure) => failure.id === gate.id)).toBe(true);
    });
  }
});

describe("every structural check has a counterexample", () => {
  it("rules-preamble-matches-loader fails when the loader order flips", () => {
    const reversed = [
      { id: "userRules:tntrules" },
      { id: "userRules:memory:global" },
      { id: "userRules:external:.codex/AGENTS.md" },
    ];
    const preamble =
      "your memory files, global instruction files, then .tntrules later".toString();
    const failures = assertRuleSourceOrder(
      reversed,
      preamble,
      RULE_SOURCE_CATEGORIES,
    );
    expect(failures.map((failure) => failure.kind)).toContain("source-order");
  });

  it("rules-preamble-matches-loader fails when a loaded source is undeclared", () => {
    const sources = [{ id: "userRules:external:.codex/AGENTS.md" }];
    const failures = assertRuleSourceOrder(
      sources,
      "your memory files and nothing else",
      RULE_SOURCE_CATEGORIES,
    );
    expect(failures.map((failure) => failure.kind)).toContain(
      "preamble-missing",
    );
  });

  it("rules-preamble-matches-loader fails on an unknown source id", () => {
    const failures = assertRuleSourceOrder(
      [{ id: "userRules:mystery" }],
      "memory files",
      RULE_SOURCE_CATEGORIES,
    );
    expect(failures.map((failure) => failure.kind)).toContain("source-kind");
  });

  it("section-id-space fails on an unnamed section and a lost marker", () => {
    const products = productsFor(DEFAULT_CONTEXT);
    const withStranger: AuditProducts = {
      sections: [
        ...products.sections,
        { name: "mystery", text: "x", volatile: true },
      ],
    };
    const registryIds = ["base", "headless", "jsonOutput"];
    const unnamed = assertSectionIdSpace(withStranger.sections, registryIds, [
      "headless",
      "jsonOutput",
    ]);
    expect(unnamed.map((failure) => failure.kind)).toContain("section-id");

    const missingMarker = assertSectionIdSpace(products.sections, registryIds, [
      "jsonOutput",
    ]);
    expect(missingMarker.map((failure) => failure.kind)).toContain(
      "marker-missing",
    );
  });

  it("no-template-residue fails on a placeholder and on stacked blank lines", () => {
    const placeholder = withSectionText(
      productsFor({ ...DEFAULT_CONTEXT, headless: true }),
      "headless",
      (text) => `${text}\n{{ modified code here }}`,
    );
    expect(
      assertNoTemplateResidue(placeholder.sections).map(
        (failure) => failure.kind,
      ),
    ).toContain("residue");

    const blankRun = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "environment",
      (text) => `${text}\n\n\n`,
    );
    expect(
      assertNoTemplateResidue(blankRun.sections).map((failure) => failure.kind),
    ).toContain("residue");
  });

  it("prompt-is-english fails on CJK text in a prompt section", () => {
    const broken = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      (text) => `${text}\nAlways answer in 中文.`,
    );
    const failures = assertPromptIsEnglish(broken.sections);
    expect(failures.map((failure) => failure.kind)).toContain("language");
    expect(failures[0].section).toBe("base");
  });

  it("no-duplicate-definition fails when a rule is restated elsewhere", () => {
    const broken = withSectionText(
      productsFor({ ...DEFAULT_CONTEXT, headless: true }),
      "headless",
      (text) => `${text}\nCheck for an equivalent line first.`,
    );
    const failures = assertNoDuplicateDefinitions(
      broken.sections,
      CONCEPT_GROUPS,
    );
    expect(failures.map((failure) => failure.kind)).toContain("duplicate");
    expect(failures[0].detail).toContain("headless");
  });

  it("skills-tool-coupling fails on a stale prompt name or a missing tool", () => {
    const brokenPrompt = withSectionText(
      productsFor(DEFAULT_CONTEXT),
      "base",
      dropPhrase("Skills tool"),
    );
    const renamed = assertPromptToolCoupling(
      brokenPrompt,
      ["Skills"],
      ["Skills"],
      "TOOL_NAME: Skills",
    );
    expect(renamed.length).toBeGreaterThan(0);

    const missingTool = assertPromptToolCoupling(
      productsFor(DEFAULT_CONTEXT),
      ["Bash"],
      ["Skills"],
      "TOOL_NAME: Skills",
    );
    expect(missingTool.length).toBeGreaterThan(0);

    const missingDefinition = assertPromptToolCoupling(
      productsFor(DEFAULT_CONTEXT),
      ["Skills"],
      ["Skills"],
      "TOOL_NAME: Bash",
    );
    expect(missingDefinition.length).toBeGreaterThan(0);
  });
});
