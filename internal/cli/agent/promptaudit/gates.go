// 会话可翻转的开关，每个都配着它拥有的段。它们同时读输入变化与提示词：
// 某段不再消失、或某条款不再出现，都会直接变红。
//
// 每个 gate 自己声明 when；测试遍历形态矩阵，只跑该形态打开的 gate。
//
// 来源：extensions/cli/src/agent/promptAudit/gates.ts
package promptaudit

// GATES 是开关能力门。
var GATES = []CapabilityGate{
	{
		ID:              "memory-clause-iff-enabled",
		When:            func(context AuditContext) bool { return context.MemoryEnabled },
		Scope:           []string{"base"},
		RequireSections: []string{"base"},
		Require: []string{
			".tnt/TNT.md",
			"~/.tnt/TNT.md",
			"check for an equivalent line first",
		},
		Why:         "With project memory on, the clause must name both loaded files and the dedupe step.",
		Regressions: []string{"#119"},
		Priority:    "p0",
	},
	{
		ID:          "memory-clause-hidden-when-off",
		When:        func(context AuditContext) bool { return !context.MemoryEnabled },
		Scope:       []string{"base"},
		Forbid:      []string{"TNT.md", "# Memory"},
		Why:         "With project memory off, teaching the model to write a memory file points it at a disabled store.",
		Regressions: []string{"#119"},
		Priority:    "p0",
	},
	{
		ID:              "headless-section-only-headless",
		When:            func(context AuditContext) bool { return context.Headless },
		RequireSections: []string{"headless"},
		Scope:           []string{"headless"},
		Require:         []string{"provide only the final answer"},
		Why:             "A headless run needs its own output contract; an interactive run must not carry it.",
		Priority:        "p1",
	},
	{
		ID:             "headless-section-absent-interactively",
		When:           func(context AuditContext) bool { return !context.Headless },
		ForbidSections: []string{"headless"},
		Why:            "The headless contract in an interactive run would suppress the questions it is allowed to ask.",
		Priority:       "p1",
	},
	{
		ID:              "plan-mode-owns-plan-section",
		When:            func(context AuditContext) bool { return context.Mode == "plan" },
		RequireSections: []string{"planMode"},
		ForbidSections:  []string{"promptProfile"},
		Why:             "Plan mode carries its own text; a profile section would be a second wording of the same rule.",
		Regressions:     []string{"#119"},
		Priority:        "p1",
	},
	{
		ID:             "plan-section-absent-outside-plan",
		When:           func(context AuditContext) bool { return context.Mode != "plan" },
		ForbidSections: []string{"planMode"},
		Why:            "Read-only plan text outside plan mode contradicts the write permission the run actually has.",
		Priority:       "p1",
	},
	{
		ID:              "profile-section-only-when-selected",
		When:            func(context AuditContext) bool { return context.Profile != "" && context.Profile != "default" },
		RequireSections: []string{"promptProfile"},
		Why:             "A selected profile must reach the prompt, or the agent is asked to work in a mode it never sees.",
		Priority:        "p1",
	},
	{
		ID:             "profile-section-absent-by-default",
		When:           func(context AuditContext) bool { return context.Profile == "" || context.Profile == "default" },
		ForbidSections: []string{"promptProfile"},
		Why:            "The default run has no profile text; adding one silently changes every session.",
		Priority:       "p1",
	},
	{
		ID:              "json-output-only-when-json",
		When:            func(context AuditContext) bool { return context.Format == "json" },
		RequireSections: []string{"jsonOutput"},
		Scope:           []string{"jsonOutput"},
		Require:         []string{"json.parse()"},
		Why:             "A JSON run needs its parseable-output contract and no other run should pay for it.",
		Priority:        "p1",
	},
	{
		ID:             "json-output-absent-otherwise",
		When:           func(context AuditContext) bool { return context.Format != "json" },
		ForbidSections: []string{"jsonOutput"},
		Why:            "The JSON output contract in a text run is dead weight in the cached prefix.",
		Priority:       "p1",
	},
}
