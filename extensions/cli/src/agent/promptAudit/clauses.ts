import type {
  ClauseAssertion,
  ConceptGroup,
  RuleSourceCategory,
} from "./assert.js";

/**
 * The semantic assertions on the shared prompt, one row per clause. A row is
 * not a sentence: it is the section heading that owns the rule, the keywords a
 * rewrite may not drop, and the order that carries the meaning. The fingerprint
 * suite still owns the bytes; these rows own "does it still say the right
 * thing, and only where it belongs".
 *
 * Every `regressions` entry is a real change this row would have caught.
 */
export const CLAUSES: readonly ClauseAssertion[] = [
  {
    id: "conflict-precedence",
    section: "base",
    anchor: "# When rules conflict",
    ordered: [
      "safety and per-action approval",
      "this system prompt",
      "latest direct instruction",
      "rule files",
      "requested scope",
      "completeness",
      "brevity",
    ],
    why: "The precedence chain is read top to bottom; a missing layer changes who wins a disagreement.",
    regressions: ["#119"],
    priority: "p0",
  },
  {
    id: "memory-clause-write-contract",
    section: "base",
    anchor: "# Memory",
    required: [
      ".tnt/TNT.md",
      "~/.tnt/TNT.md",
      "equivalent line",
      "does not need separate approval",
      ".tnt/memory/",
      "~/.tnt/teams/<team>/memory/",
    ],
    why: "Every store the clause names is one it can write to: the legacy TNT.md files are still loaded whole, and a new note goes one-file-per-memory into the directory whose scope matches it. The dedupe check and the approval exception keep the clause from colliding with # Escalation.",
    regressions: ["#119"],
    priority: "p0",
  },
  {
    id: "headless-outranks-ask",
    section: "headless",
    anchor: "IMPORTANT: You are running in headless mode",
    required: [
      "no question can be answered mid-task",
      "report the blocker instead of asking",
    ],
    after: "base",
    why: "Headless runs cannot ask; the section that says so has to come after the base rule that says to ask.",
    priority: "p1",
  },
  {
    id: "plan-readonly-and-handoff",
    section: "planMode",
    anchor: '<context name="planMode">',
    required: [
      "documentation files",
      "must not change code",
      "switch to agent mode",
    ],
    why: "Plan mode is one rule with three parts: what it may write, what it forbids, and how the user leaves it.",
    regressions: ["#119"],
    priority: "p1",
  },
  {
    id: "ime-preserved",
    section: "base",
    anchor: "# Building user interfaces",
    required: ["preserve text input behavior", "IME"],
    why: "PRODUCT.md makes IME a product constraint; losing it in the prompt lets a UI change break input composition silently.",
    priority: "p1",
  },
  {
    id: "language-follows-user",
    section: "base",
    anchor: "# Communication style",
    required: ["use the user's language"],
    forbidden: ["locale"],
    why: "The reply language follows what the user wrote; the UI locale is a separate setting and must not be presented as the same axis.",
    priority: "p1",
  },
  {
    id: "secrets-never-quoted",
    section: "base",
    anchor: "# Secrets and private data",
    required: [
      "name the location and mask the value",
      "do not send local secrets off this machine",
    ],
    why: "One clause covers echoing a secret back and one covers sending it out; dropping either turns a safety rule into a style note.",
    priority: "p0",
  },
  {
    id: "escalation-four-gates",
    section: "base",
    anchor: "# Escalation",
    required: [
      "destructive command",
      "outside the workspace",
      "outside this machine",
      "gui application",
      "an approval given once is not a standing approval",
    ],
    why: "Each escalation class is a boundary the agent must stop at; a missing class reads as permission.",
    priority: "p0",
  },
  {
    id: "delegation-discipline",
    section: "base",
    anchor: "# Delegating work",
    ordered: [
      "subagent for one focused task",
      "workflow for deterministic fan-out",
      "summonteam for a role roster",
      "peer for independent views",
      "read a child's report yourself",
      "self-contained spec",
      "session_id",
      "fresh child",
      "verifier is never the implementer",
      "completion arrives as a user message",
      "taskoutput",
    ],
    why: "Delegation is only a loop if the parent keeps ownership: pick the primitive, read and synthesize the report, write a self-contained spec, keep verification independent, and take the background completion instead of polling.",
    priority: "p1",
  },
  {
    id: "verification-evidence",
    section: "base",
    anchor: "# Verification and evidence",
    required: ["never claim a test passed", "unverified"],
    why: "The anti-fabrication rule is the point of the section; without these two phrases it degrades into advice.",
    priority: "p0",
  },
  {
    id: "environment-facts",
    section: "environment",
    anchor:
      "Here is useful information about the environment you are running in:",
    ordered: ["Working directory:", "Platform:", "Today's date:"],
    required: ["Model:", "Hostname:", "Local time:", "Battery:"],
    why: "The environment block is where the model learns which model it is and what machine it sits on; dropping those lines leaves identity and battery questions unanswerable from context.",
    priority: "p1",
  },
];

/**
 * A source category is matched by id prefix and named in RULES_PREAMBLE. The
 * declaration and collectSharedRuleSources are one contract; the assertion
 * compares them instead of trusting either alone.
 */
export const RULE_SOURCE_CATEGORIES: readonly RuleSourceCategory[] = [
  {
    id: "memory",
    pattern: /^userRules:memory:/,
    preamble: "memory files",
  },
  {
    id: "global",
    pattern: /^userRules:external:/,
    preamble: "global instruction files",
  },
  {
    id: "project",
    pattern: /^userRules:agent:/,
    preamble: "project instruction files",
  },
  {
    id: "tntrules",
    pattern: /^userRules:tntrules$/,
    preamble: ".tntrules",
  },
  {
    id: "agent-local",
    pattern: /^userRules:agent-local$/,
    preamble: "AGENTS.local.md",
  },
  {
    id: "cli",
    pattern: /^userRules:cli:/,
    preamble: "--rule flags",
  },
  {
    id: "config",
    pattern: /^userRules:config:/,
    preamble: "config.yaml rules",
  },
  {
    id: "markdown",
    pattern: /^userRules:rule:/,
    preamble: ".tnt/rules/",
  },
  {
    id: "rtk",
    pattern: /^userRules:rtk-guidance$/,
  },
  {
    id: "trailing",
    pattern: /^userRules:(goal|team|convoke)$/,
  },
];

/**
 * Rules that may only be stated once. Repeating a definition in a second
 * section is how the prompt drifted in the first place: the copy that gets
 * edited later wins and the other one stays behind, saying something else.
 */
export const CONCEPT_GROUPS: readonly ConceptGroup[] = [
  {
    id: "plan-read-only",
    needles: ["must not change code", "cannot modify the project"],
    why: "Plan mode's read-only rule belongs to the planMode section alone.",
  },
  {
    id: "review-coverage",
    needles: ["match coverage to the request", "inspect all relevant sections"],
    why: "A profile refers to the base review rules instead of restating them.",
  },
  {
    id: "memory-write",
    needles: ["# memory", "check for an equivalent line first"],
    why: "Memory has one write contract, in the base clause.",
  },
];

/**
 * Tool names the base prompt tells the model to call. Each must exist in the
 * built-in catalog under the same name, so a rename or a removal cannot leave
 * the prompt pointing at nothing.
 */
export const PROMPT_TOOL_MENTIONS: readonly string[] = ["Skills"];
