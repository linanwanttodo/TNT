import fs from "fs";
import os from "os";
import path from "path";
import { fileURLToPath } from "url";

import { collectSharedRuleSources } from "core/prompt/ruleSources.js";
import {
  SECTION_REGISTRY,
  SYSTEM_SECTION_MARKERS,
  basePromptText,
  buildEnvironmentSection,
  buildSystemMessageSections,
  joinSystemMessageSections,
} from "core/prompt/systemMessage.js";
import { BUILT_IN_TOOL_NAMES } from "core/tools/builtInToolNames.js";
import { generateToolsSystemMessage } from "core/tools/systemMessageTools/buildToolsSystemMessage.js";
import type { SystemMessageToolsFramework } from "core/tools/systemMessageTools/types.js";
import { describe, expect, it } from "vitest";

import {
  assertClause,
  assertGate,
  formatFailures,
  type AuditContext,
  type AuditProducts,
} from "./assert.js";
import {
  CLAUSES,
  CONCEPT_GROUPS,
  PROMPT_TOOL_MENTIONS,
  RULE_SOURCE_CATEGORIES,
} from "./clauses.js";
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
 * The audit reads the same product a session bills: the sections built by
 * `core/prompt/systemMessage.ts`. Nothing here goes through the CLI's
 * ServiceContainer, plugins or the user's own files, so the result is a
 * property of the prompt and not of the machine running the suite.
 */
const ENVIRONMENT_TEXT = `
Here is useful information about the environment you are running in:
<env>
Working directory: /tmp/tnt-prompt-audit
Is directory a git repo: true
Platform: linux
OS: Linux 6.8.0
Hostname: audit-host
Model: audit-model (provider: openai)
Today's date: 2026-01-01
Local time: 00:00 (UTC+00:00)
Battery: 50% (discharging)
</env>`;

const FIXTURE_RULES = [
  { id: "userRules:agent:AGENTS.md", text: "Project conventions." },
];

interface Located {
  readonly label: string;
  readonly context: AuditContext;
}

const DEFAULT_CONTEXT: AuditContext = {
  memoryEnabled: true,
  headless: false,
  mode: "default",
  toolNames: BUILT_IN_TOOL_NAMES,
};

const SHAPES: readonly Located[] = [
  { label: "tui", context: DEFAULT_CONTEXT },
  { label: "tui-json", context: { ...DEFAULT_CONTEXT, format: "json" } },
  { label: "headless", context: { ...DEFAULT_CONTEXT, headless: true } },
  {
    label: "headless-json",
    context: { ...DEFAULT_CONTEXT, headless: true, format: "json" },
  },
  { label: "plan", context: { ...DEFAULT_CONTEXT, mode: "plan" } },
  {
    label: "plan-headless",
    context: { ...DEFAULT_CONTEXT, mode: "plan", headless: true },
  },
  { label: "debug-profile", context: { ...DEFAULT_CONTEXT, profile: "debug" } },
  {
    label: "memory-off",
    context: { ...DEFAULT_CONTEXT, memoryEnabled: false },
  },
  {
    label: "memory-off-headless",
    context: { ...DEFAULT_CONTEXT, memoryEnabled: false, headless: true },
  },
];

function productsFor(
  context: AuditContext,
  options: {
    ruleSources?: readonly { id: string; text: string }[];
    outputStyle?: { name: string; prompt: string };
  } = {},
): AuditProducts {
  return {
    sections: buildSystemMessageSections({
      mode: context.mode,
      format: context.format,
      headless: context.headless,
      profile: context.profile,
      baseText: basePromptText(context.memoryEnabled),
      environmentText: ENVIRONMENT_TEXT,
      outputStyle: options.outputStyle,
      ruleSources: options.ruleSources ?? [],
    }),
  };
}

function contextForClause(section: string): AuditContext {
  if (section === "planMode") return { ...DEFAULT_CONTEXT, mode: "plan" };
  if (section === "headless") return { ...DEFAULT_CONTEXT, headless: true };
  return DEFAULT_CONTEXT;
}

describe("prompt audit: clause assertions", () => {
  for (const clause of CLAUSES) {
    it(`${clause.id}`, () => {
      const context = contextForClause(clause.section);
      const failures = assertClause(clause, productsFor(context));
      expect(formatFailures(failures)).toBe("");
    });
  }

  it("keeps clause ids unique and every regression cited", () => {
    const ids = CLAUSES.map((clause) => clause.id);
    expect(new Set(ids).size).toBe(ids.length);
    expect(
      CLAUSES.filter((clause) => clause.priority === "p0").length,
    ).toBeGreaterThan(0);
  });
});

describe("prompt audit: switch gates", () => {
  for (const gate of GATES) {
    it(`${gate.id}`, () => {
      for (const shape of SHAPES) {
        if (!gate.when(shape.context)) continue;
        const failures = assertGate(
          gate,
          productsFor(shape.context),
          shape.context,
        );
        expect(
          formatFailures(failures),
          `${gate.id} failed for the ${shape.label} shape`,
        ).toBe("");
      }
    });
  }
});

describe("prompt audit: rules preamble matches the loader", () => {
  it("rules-preamble-matches-loader", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-prompt-audit-"));
    const home = path.join(root, "home");
    const project = path.join(root, "project");
    fs.mkdirSync(path.join(home, ".codex"), { recursive: true });
    fs.mkdirSync(path.join(project, ".git"), { recursive: true });
    fs.writeFileSync(path.join(home, ".codex", "AGENTS.md"), "GLOBAL-RULE");
    fs.writeFileSync(path.join(project, "AGENTS.md"), "PROJECT-RULE");
    fs.writeFileSync(path.join(project, ".tntrules"), "TNT-RULES");
    fs.writeFileSync(path.join(project, "AGENTS.local.md"), "LOCAL-RULE");

    const sources = await collectSharedRuleSources({
      cwd: project,
      home,
      leadingSources: [
        { id: "userRules:memory:global", text: "GLOBAL-MEMORY" },
        { id: "userRules:memory:project", text: "PROJECT-MEMORY" },
      ],
      trailingSources: [{ id: "userRules:goal", text: "GOAL" }],
      additionalRules: ["flag-rule"],
      processRule: async (spec) => `CLI-RULE:${spec}`,
      configYamlRules: async () => ["CONFIG-RULE"],
      markdownRules: () => [
        {
          rule: "MARKDOWN-RULE",
          name: "rule",
          sourceFile: path.join(project, "rules", "rule.md"),
        },
      ],
      rtkGuidance: "RTK-GUIDANCE",
    });

    const ids = sources.map((source) => source.id);
    expect(ids).toEqual([
      "userRules:memory:global",
      "userRules:memory:project",
      "userRules:external:.codex/AGENTS.md",
      "userRules:agent:AGENTS.md",
      "userRules:tntrules",
      "userRules:agent-local",
      "userRules:cli:0",
      expect.stringContaining("userRules:config:"),
      expect.stringContaining("userRules:rule:"),
      "userRules:rtk-guidance",
      "userRules:goal",
    ]);

    const failures = assertRuleSourceOrder(
      sources,
      (await import("core/prompt/systemMessage.js")).RULES_PREAMBLE,
      RULE_SOURCE_CATEGORIES,
    );
    expect(formatFailures(failures)).toBe("");
  });
});

describe("prompt audit: section id space", () => {
  it("section-id-space", () => {
    const registryIds = SECTION_REGISTRY.map((definition) => definition.id);
    const markerNames = SYSTEM_SECTION_MARKERS.map((marker) => marker.name);
    const products = productsFor(DEFAULT_CONTEXT, {
      ruleSources: FIXTURE_RULES,
      outputStyle: { name: "custom", prompt: "Answer tersely." },
    });

    const failures = assertSectionIdSpace(
      products.sections,
      registryIds,
      markerNames,
    );
    expect(formatFailures(failures)).toBe("");
    expect(products.sections.map((section) => section.name)).toEqual(
      expect.arrayContaining([
        "base",
        "outputStyle",
        "userRules",
        "userRules:end",
        "environment",
      ]),
    );
  });
});

describe("prompt audit: residue and language", () => {
  it("no-template-residue", () => {
    for (const shape of SHAPES) {
      const products = productsFor(shape.context, {
        ruleSources: FIXTURE_RULES,
        outputStyle: { name: "custom", prompt: "Answer tersely." },
      });
      expect(
        formatFailures(assertNoTemplateResidue(products.sections)),
        `residue in the ${shape.label} shape`,
      ).toBe("");
    }
  });

  it("prompt-is-english", () => {
    for (const shape of SHAPES) {
      expect(
        formatFailures(
          assertPromptIsEnglish(productsFor(shape.context).sections),
        ),
        `CJK text in the ${shape.label} shape`,
      ).toBe("");
    }
  });
});

describe("prompt audit: one definition per concept", () => {
  it("no-duplicate-definition", () => {
    for (const shape of SHAPES) {
      const failures = assertNoDuplicateDefinitions(
        productsFor(shape.context).sections,
        CONCEPT_GROUPS,
      );
      expect(
        formatFailures(failures),
        `duplicate definition in the ${shape.label} shape`,
      ).toBe("");
    }
  });
});

const TOOL_FRAMEWORK: SystemMessageToolsFramework = {
  acceptedToolCallStarts: [],
  toolCallStateToSystemToolCall: () => "",
  handleToolCallBuffer: () => undefined,
  toolToSystemToolDefinition: (tool) => `TOOL_NAME: ${tool.function.name}`,
  systemMessagePrefix: "These tools exist.",
  systemMessageSuffix: "Call one by name.",
  exampleDynamicToolDefinition: "DEFINITION",
  exampleDynamicToolCall: "CALL",
  createSystemMessageExampleCall: (toolName) => `TOOL_NAME: ${toolName}`,
};

function toolsMessageFor(names: readonly string[]): string {
  type ToolLike = Parameters<typeof generateToolsSystemMessage>[0][number];
  const tools = names.map(
    (name) =>
      ({
        type: "function",
        displayTitle: name,
        group: name,
        readonly: true,
        function: { name, description: `${name} tool`, parameters: {} },
        systemMessageDescription: { prefix: `${name} tool`, exampleArgs: [] },
      }) as unknown as ToolLike,
  );
  return generateToolsSystemMessage(tools, TOOL_FRAMEWORK);
}

describe("prompt audit: prompt names only tools that exist", () => {
  it("skills-tool-coupling", () => {
    const products = productsFor(DEFAULT_CONTEXT);
    const failures = assertPromptToolCoupling(
      products,
      BUILT_IN_TOOL_NAMES,
      PROMPT_TOOL_MENTIONS,
      toolsMessageFor(BUILT_IN_TOOL_NAMES),
    );
    expect(formatFailures(failures)).toBe("");
  });
});

describe("prompt audit: prompt and product doc agree on IME", () => {
  it("ime-preserved", () => {
    const repoRoot = path.resolve(
      path.dirname(fileURLToPath(import.meta.url)),
      "../../../../..",
    );
    const productDoc = fs.readFileSync(
      path.join(repoRoot, "PRODUCT.md"),
      "utf-8",
    );
    expect(productDoc).toContain("preserves IME");

    const clause = CLAUSES.find((entry) => entry.id === "ime-preserved");
    expect(clause).toBeDefined();
    expect(
      formatFailures(assertClause(clause!, productsFor(DEFAULT_CONTEXT))),
    ).toBe("");
  });
});

/**
 * The audit is worth its maintenance only if the base it reads is the base a
 * session builds. Guard the join as well: the clauses read sections, and a
 * builder that stopped emitting `base` would pass every one of them.
 */
describe("prompt audit: the product is the assembled prefix", () => {
  it("reads a non-trivial base and the full join", () => {
    const products = productsFor(DEFAULT_CONTEXT);
    const base = products.sections.find((section) => section.name === "base");
    expect(base?.text.length).toBeGreaterThan(4000);
    expect(joinSystemMessageSections(products.sections)).toContain(
      "# When rules conflict",
    );
  });
});

describe("prompt audit: environment block carries identity and machine facts", () => {
  it("environment-facts-render-from-the-builder", () => {
    const environmentText = buildEnvironmentSection({
      cwd: "/tmp/tnt-prompt-audit",
      isGitRepo: true,
      gitStatus: "Working tree clean",
      platform: "linux",
      date: "2026-01-01",
      os: "Linux 6.8.0",
      hostname: "audit-host",
      model: "audit-model",
      provider: "openai",
      localTime: "00:00 (UTC+00:00)",
      battery: { percent: 50, state: "discharging" },
    });
    const products: AuditProducts = {
      sections: buildSystemMessageSections({
        mode: DEFAULT_CONTEXT.mode,
        baseText: basePromptText(DEFAULT_CONTEXT.memoryEnabled),
        environmentText,
        ruleSources: [],
      }),
    };
    const clause = CLAUSES.find((entry) => entry.id === "environment-facts");
    expect(clause).toBeDefined();
    expect(formatFailures(assertClause(clause!, products))).toBe("");

    const environmentSection = products.sections.find(
      (section) => section.name === "environment",
    );
    // Machine identity sits in the volatile section, so a rebuilt prompt can
    // change it without moving the cached prefix.
    expect(environmentSection?.volatile).toBe(true);
    expect(environmentSection?.text).toContain(
      "Model: audit-model (provider: openai)",
    );
    expect(environmentSection?.text).toContain("Battery: 50% (discharging)");
    expect(environmentSection?.text).toContain("Hostname: audit-host");
  });

  it("environment-facts-omit-unknown-platform-details", () => {
    const environmentText = buildEnvironmentSection({
      cwd: "/tmp/tnt-prompt-audit",
      isGitRepo: false,
      gitStatus: "Not a git repository",
      platform: "linux",
      date: "2026-01-01",
    });
    expect(environmentText).not.toContain("Battery:");
    expect(environmentText).not.toContain("Model:");
  });
});
