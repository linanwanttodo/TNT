import type { CapabilityGate } from "./assert.js";

/**
 * The switches a session can flip, each paired with the section it owns. These
 * are the assertions the old suite never had: they read an input change and the
 * prompt together, so a section that stops disappearing - or a clause that
 * stops appearing - turns red instead of shipping quietly.
 *
 * Every gate states its own `when`; the test walks the matrix of shapes and
 * runs only the gates each shape turns on.
 */
export const GATES: readonly CapabilityGate[] = [
  {
    id: "memory-clause-iff-enabled",
    when: (context) => context.memoryEnabled,
    scope: ["base"],
    requireSections: ["base"],
    require: [
      ".tnt/TNT.md",
      "~/.tnt/TNT.md",
      "check for an equivalent line first",
    ],
    why: "With project memory on, the clause must name both loaded files and the dedupe step.",
    regressions: ["#119"],
    priority: "p0",
  },
  {
    id: "memory-clause-hidden-when-off",
    when: (context) => !context.memoryEnabled,
    scope: ["base"],
    forbid: ["TNT.md", "# Memory"],
    why: "With project memory off, teaching the model to write a memory file points it at a disabled store.",
    regressions: ["#119"],
    priority: "p0",
  },
  {
    id: "headless-section-only-headless",
    when: (context) => context.headless,
    requireSections: ["headless"],
    scope: ["headless"],
    require: ["provide only the final answer"],
    why: "A headless run needs its own output contract; an interactive run must not carry it.",
    priority: "p1",
  },
  {
    id: "headless-section-absent-interactively",
    when: (context) => !context.headless,
    forbidSections: ["headless"],
    why: "The headless contract in an interactive run would suppress the questions it is allowed to ask.",
    priority: "p1",
  },
  {
    id: "plan-mode-owns-plan-section",
    when: (context) => context.mode === "plan",
    requireSections: ["planMode"],
    forbidSections: ["promptProfile"],
    why: "Plan mode carries its own text; a profile section would be a second wording of the same rule.",
    regressions: ["#119"],
    priority: "p1",
  },
  {
    id: "plan-section-absent-outside-plan",
    when: (context) => context.mode !== "plan",
    forbidSections: ["planMode"],
    why: "Read-only plan text outside plan mode contradicts the write permission the run actually has.",
    priority: "p1",
  },
  {
    id: "profile-section-only-when-selected",
    when: (context) =>
      context.profile !== undefined && context.profile !== "default",
    requireSections: ["promptProfile"],
    why: "A selected profile must reach the prompt, or the agent is asked to work in a mode it never sees.",
    priority: "p1",
  },
  {
    id: "profile-section-absent-by-default",
    when: (context) =>
      context.profile === undefined || context.profile === "default",
    forbidSections: ["promptProfile"],
    why: "The default run has no profile text; adding one silently changes every session.",
    priority: "p1",
  },
  {
    id: "json-output-only-when-json",
    when: (context) => context.format === "json",
    requireSections: ["jsonOutput"],
    scope: ["jsonOutput"],
    require: ["json.parse()"],
    why: "A JSON run needs its parseable-output contract and no other run should pay for it.",
    priority: "p1",
  },
  {
    id: "json-output-absent-otherwise",
    when: (context) => context.format !== "json",
    forbidSections: ["jsonOutput"],
    why: "The JSON output contract in a text run is dead weight in the cached prefix.",
    priority: "p1",
  },
];
