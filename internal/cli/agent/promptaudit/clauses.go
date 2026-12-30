// 共享提示词的语义断言表，一行一个条款。一行不是一句话：它是拥有该规则的段标题、
// 重写不得丢掉的关键词，以及承载意义的顺序。
//
// 每个 regressions 条目都是这一行真的会抓住的历史改动。
//
// 来源：extensions/cli/src/agent/promptAudit/clauses.ts
package promptaudit

import "regexp"

// CLAUSES 是共享提示词上的语义断言。
var CLAUSES = []ClauseAssertion{
	{
		ID:      "conflict-precedence",
		Section: "base",
		Anchor:  "# When rules conflict",
		Ordered: []string{
			"safety and per-action approval",
			"this system prompt",
			"latest direct instruction",
			"rule files",
			"requested scope",
			"completeness",
			"brevity",
		},
		Why:         "The precedence chain is read top to bottom; a missing layer changes who wins a disagreement.",
		Regressions: []string{"#119"},
		Priority:    "p0",
	},
	{
		ID:      "memory-clause-write-contract",
		Section: "base",
		Anchor:  "# Memory",
		Required: []string{
			".tnt/TNT.md",
			"~/.tnt/TNT.md",
			"equivalent line",
			"does not need separate approval",
			".tnt/memory/",
			"~/.tnt/teams/<team>/memory/",
		},
		Why:         "Every store the clause names is one it can write to: the legacy TNT.md files are still loaded whole, and a new note goes one-file-per-memory into the directory whose scope matches it. The dedupe check and the approval exception keep the clause from colliding with # Escalation.",
		Regressions: []string{"#119"},
		Priority:    "p0",
	},
	{
		ID:      "headless-outranks-ask",
		Section: "headless",
		Anchor:  "IMPORTANT: You are running in headless mode",
		Required: []string{
			"no question can be answered mid-task",
			"report the blocker instead of asking",
		},
		After:    "base",
		Why:      "Headless runs cannot ask; the section that says so has to come after the base rule that says to ask.",
		Priority: "p1",
	},
	{
		ID:      "plan-readonly-and-handoff",
		Section: "planMode",
		Anchor:  `<context name="planMode">`,
		Required: []string{
			"documentation files",
			"must not change code",
			"switch to agent mode",
		},
		Why:         "Plan mode is one rule with three parts: what it may write, what it forbids, and how the user leaves it.",
		Regressions: []string{"#119"},
		Priority:    "p1",
	},
	{
		ID:      "ime-preserved",
		Section: "base",
		Anchor:  "# Building user interfaces",
		Required: []string{
			"preserve text input behavior",
			"IME",
		},
		Why:      "PRODUCT.md makes IME a product constraint; losing it in the prompt lets a UI change break input composition silently.",
		Priority: "p1",
	},
	{
		ID:       "language-follows-user",
		Section:  "base",
		Anchor:   "# Communication style",
		Required: []string{"use the user's language"},
		Forbidden: []string{
			"locale",
		},
		Why:      "The reply language follows what the user wrote; the UI locale is a separate setting and must not be presented as the same axis.",
		Priority: "p1",
	},
	{
		ID:      "secrets-never-quoted",
		Section: "base",
		Anchor:  "# Secrets and private data",
		Required: []string{
			"name the location and mask the value",
			"do not send local secrets off this machine",
		},
		Why:      "One clause covers echoing a secret back and one covers sending it out; dropping either turns a safety rule into a style note.",
		Priority: "p0",
	},
	{
		ID:      "escalation-four-gates",
		Section: "base",
		Anchor:  "# Escalation",
		Required: []string{
			"destructive command",
			"outside the workspace",
			"outside this machine",
			"gui application",
			"an approval given once is not a standing approval",
		},
		Why:      "Each escalation class is a boundary the agent must stop at; a missing class reads as permission.",
		Priority: "p0",
	},
	{
		ID:      "delegation-discipline",
		Section: "base",
		Anchor:  "# Delegating work",
		Ordered: []string{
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
		},
		Why:      "Delegation is only a loop if the parent keeps ownership: pick the primitive, read and synthesize the report, write a self-contained spec, keep verification independent, and take the background completion instead of polling.",
		Priority: "p1",
	},
	{
		ID:      "verification-evidence",
		Section: "base",
		Anchor:  "# Verification and evidence",
		Required: []string{
			"never claim a test passed",
			"unverified",
		},
		Why:      "The anti-fabrication rule is the point of the section; without these two phrases it degrades into advice.",
		Priority: "p0",
	},
	{
		ID:      "environment-facts",
		Section: "environment",
		Anchor:  "Here is useful information about the environment you are running in:",
		Ordered: []string{"Working directory:", "Platform:", "Today's date:"},
		Required: []string{
			"Model:",
			"Hostname:",
			"Local time:",
			"Battery:",
		},
		Why:      "The environment block is where the model learns which model it is and what machine it sits on; dropping those lines leaves identity and battery questions unanswerable from context.",
		Priority: "p1",
	},
}

// RULE_SOURCE_CATEGORIES 按 id 前缀匹配来源，并在 RULES_PREAMBLE 里被命名；
// 声明与 collectSharedRuleSources 是同一个契约。
var RULE_SOURCE_CATEGORIES = []RuleSourceCategory{
	{ID: "memory", Pattern: regexp.MustCompile(`^userRules:memory:`), Preamble: "memory files"},
	{ID: "global", Pattern: regexp.MustCompile(`^userRules:external:`), Preamble: "global instruction files"},
	{ID: "project", Pattern: regexp.MustCompile(`^userRules:agent:`), Preamble: "project instruction files"},
	{ID: "tntrules", Pattern: regexp.MustCompile(`^userRules:tntrules$`), Preamble: ".tntrules"},
	{ID: "agent-local", Pattern: regexp.MustCompile(`^userRules:agent-local$`), Preamble: "AGENTS.local.md"},
	{ID: "cli", Pattern: regexp.MustCompile(`^userRules:cli:`), Preamble: "--rule flags"},
	{ID: "config", Pattern: regexp.MustCompile(`^userRules:config:`), Preamble: "config.yaml rules"},
	{ID: "markdown", Pattern: regexp.MustCompile(`^userRules:rule:`), Preamble: ".tnt/rules/"},
	{ID: "rtk", Pattern: regexp.MustCompile(`^userRules:rtk-guidance$`)},
	{ID: "trailing", Pattern: regexp.MustCompile(`^userRules:(goal|team|convoke)$`)},
}

// CONCEPT_GROUPS 是只能陈述一次的规则：第二次重复定义会让后改的那份赢，
// 另一份留在原地说着别的话。
var CONCEPT_GROUPS = []ConceptGroup{
	{
		ID:      "plan-read-only",
		Needles: []string{"must not change code", "cannot modify the project"},
		Why:     "Plan mode's read-only rule belongs to the planMode section alone.",
	},
	{
		ID:      "review-coverage",
		Needles: []string{"match coverage to the request", "inspect all relevant sections"},
		Why:     "A profile refers to the base review rules instead of restating them.",
	},
	{
		ID:      "memory-write",
		Needles: []string{"# memory", "check for an equivalent line first"},
		Why:     "Memory has one write contract, in the base clause.",
	},
}

// PROMPT_TOOL_MENTIONS 是基础提示词让模型调用的工具名；每个都必须在内置目录里以同名存在。
var PROMPT_TOOL_MENTIONS = []string{"Skills"}
