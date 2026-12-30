// 每条断言的维护方式：故意破坏提示词，检查拥有该规则的那一行变红。
// 没人见过它失败的断言，就是一条有成本的注释。这些破坏针对产物而非源码树，
// 所以记录在 CI 里可重复。
//
// 来源：extensions/cli/src/agent/promptAudit/audit.mutation.test.ts
package promptaudit_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/agent/promptaudit"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

const mutationEnvironmentText = "\nWorking directory: /tmp/tnt-prompt-audit\nPlatform: linux\nToday's date: 2026-01-01\nModel: audit-model\nHostname: audit-host\nLocal time: 00:00 (UTC+00:00)\nBattery: 50% (discharging)"

var mutationDefaultContext = promptaudit.AuditContext{
	MemoryEnabled: true,
	Headless:      false,
	Mode:          "default",
	ToolNames:     []string{"Skills", "Bash", "Read"},
}

func mutationProductsFor(context promptaudit.AuditContext) promptaudit.AuditProducts {
	return promptaudit.AuditProducts{Sections: prompt.BuildSystemMessageSections(prompt.SystemMessageAssemblyInput{
		Mode:            context.Mode,
		Format:          context.Format,
		Headless:        context.Headless,
		Profile:         context.Profile,
		BaseText:        prompt.BasePromptText(context.MemoryEnabled),
		EnvironmentText: mutationEnvironmentText,
		RuleSources:     []prompt.RuleSource{},
	})}
}

func withSectionText(products promptaudit.AuditProducts, name string, edit func(string) string) promptaudit.AuditProducts {
	sections := make([]prompt.SystemMessageSection, len(products.Sections))
	copy(sections, products.Sections)
	for i := range sections {
		if sections[i].Name == name {
			sections[i].Text = edit(sections[i].Text)
		}
	}
	return promptaudit.AuditProducts{Sections: sections}
}

func mutationDropPhrase(needle string) func(string) string {
	pattern := regexp.MustCompile("(?i)" + regexp.QuoteMeta(needle))
	return func(text string) string {
		return pattern.ReplaceAllString(text, "REWORDED")
	}
}

func mutationContextForClause(section string) promptaudit.AuditContext {
	if section == "planMode" {
		c := mutationDefaultContext
		c.Mode = "plan"
		return c
	}
	if section == "headless" {
		c := mutationDefaultContext
		c.Headless = true
		return c
	}
	return mutationDefaultContext
}

func clauseByID(id string) promptaudit.ClauseAssertion {
	for _, clause := range promptaudit.CLAUSES {
		if clause.ID == id {
			return clause
		}
	}
	return promptaudit.ClauseAssertion{}
}

func TestEveryClauseRowHasCounterexample(t *testing.T) {
	t.Run("covers all clause rows", func(t *testing.T) {
		if len(promptaudit.CLAUSES) < 9 {
			t.Fatalf("expected at least 9 clauses, got %d", len(promptaudit.CLAUSES))
		}
	})

	for _, clause := range promptaudit.CLAUSES {
		clause := clause
		t.Run(clause.ID+" fails when its wording is broken", func(t *testing.T) {
			context := mutationContextForClause(clause.Section)
			keyword := ""
			if len(clause.Ordered) > 0 {
				keyword = clause.Ordered[0]
			} else if len(clause.Required) > 0 {
				keyword = clause.Required[0]
			}
			if keyword == "" {
				t.Fatalf("%s has no keyword to break", clause.ID)
			}

			broken := withSectionText(mutationProductsFor(context), clause.Section, mutationDropPhrase(keyword))
			failures := promptaudit.AssertClause(clause, broken)
			if len(failures) == 0 {
				t.Fatal("expected failures")
			}
			for _, failure := range failures {
				if failure.ID != clause.ID {
					t.Fatalf("unexpected failure id: %s", failure.ID)
				}
			}
			message := promptaudit.FormatFailures(failures)
			for _, want := range []string{clause.ID, clause.Section, "section excerpt"} {
				if !strings.Contains(message, want) {
					t.Errorf("message missing %q:\n%s", want, message)
				}
			}
		})
	}

	t.Run("conflict-precedence names the missing layer, not just the section", func(t *testing.T) {
		clause := clauseByID("conflict-precedence")
		broken := withSectionText(mutationProductsFor(mutationDefaultContext), "base", mutationDropPhrase("latest direct instruction"))
		message := promptaudit.FormatFailures(promptaudit.AssertClause(clause, broken))
		if !strings.Contains(message, `missing ordered keyword: "latest direct instruction"`) {
			t.Errorf("message missing missing-keyword detail:\n%s", message)
		}
		if !strings.Contains(message, "found instead") {
			t.Errorf("message missing found-instead detail:\n%s", message)
		}
	})

	t.Run("conflict-precedence fails when the chain is reordered", func(t *testing.T) {
		clause := clauseByID("conflict-precedence")
		broken := withSectionText(mutationProductsFor(mutationDefaultContext), "base", func(text string) string {
			text = strings.Replace(text, "safety and per-action approval", "SWAP-A", 1)
			text = strings.Replace(text, "then brevity", "then safety and per-action approval", 1)
			text = strings.Replace(text, "SWAP-A", "brevity", 1)
			return text
		})
		failures := promptaudit.AssertClause(clause, broken)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureOutOfOrder {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected out-of-order failure, got %v", failures)
		}
	})

	t.Run("a missing anchor is its own failure", func(t *testing.T) {
		clause := clauseByID("verification-evidence")
		broken := withSectionText(mutationProductsFor(mutationDefaultContext), "base", func(text string) string {
			return strings.Replace(text, "# Verification and evidence", "# Assurance", 1)
		})
		failures := promptaudit.AssertClause(clause, broken)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureAnchorMissing {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected anchor-missing failure, got %v", failures)
		}
	})

	t.Run("language-follows-user fails when a locale setting is introduced", func(t *testing.T) {
		clause := clauseByID("language-follows-user")
		broken := withSectionText(mutationProductsFor(mutationDefaultContext), "base", func(text string) string {
			return strings.Replace(text, "Use the user's language", "Use the language set by the locale", 1)
		})
		failures := promptaudit.AssertClause(clause, broken)
		kinds := map[promptaudit.FailureKind]struct{}{}
		for _, failure := range failures {
			kinds[failure.Kind] = struct{}{}
		}
		if _, ok := kinds[promptaudit.FailureForbiddenPresent]; !ok {
			t.Errorf("expected forbidden-present failure, got %v", failures)
		}
		if _, ok := kinds[promptaudit.FailureMissingRequired]; !ok {
			t.Errorf("expected missing-required failure, got %v", failures)
		}
	})
}

func TestEverySwitchGateHasCounterexample(t *testing.T) {
	type gateCase struct {
		id       string
		context  promptaudit.AuditContext
		products promptaudit.AuditProducts
		edit     func(promptaudit.AuditProducts) promptaudit.AuditProducts
	}
	off := mutationDefaultContext
	off.MemoryEnabled = false
	headless := mutationDefaultContext
	headless.Headless = true
	plan := mutationDefaultContext
	plan.Mode = "plan"
	debug := mutationDefaultContext
	debug.Profile = "debug"
	jsonFormat := mutationDefaultContext
	jsonFormat.Format = "json"

	cases := []gateCase{
		{
			id:       "memory-clause-iff-enabled",
			context:  mutationDefaultContext,
			products: mutationProductsFor(off),
		},
		{
			id:       "memory-clause-iff-enabled",
			context:  mutationDefaultContext,
			products: mutationProductsFor(mutationDefaultContext),
			edit: func(products promptaudit.AuditProducts) promptaudit.AuditProducts {
				return withSectionText(products, "base", mutationDropPhrase("equivalent line"))
			},
		},
		{
			id:       "memory-clause-hidden-when-off",
			context:  off,
			products: mutationProductsFor(mutationDefaultContext),
		},
		{
			id:       "headless-section-only-headless",
			context:  headless,
			products: mutationProductsFor(mutationDefaultContext),
		},
		{
			id:       "headless-section-absent-interactively",
			context:  mutationDefaultContext,
			products: mutationProductsFor(headless),
		},
		{
			id:       "plan-mode-owns-plan-section",
			context:  plan,
			products: mutationProductsFor(mutationDefaultContext),
		},
		{
			id:       "plan-section-absent-outside-plan",
			context:  mutationDefaultContext,
			products: mutationProductsFor(plan),
		},
		{
			id:       "profile-section-only-when-selected",
			context:  debug,
			products: mutationProductsFor(mutationDefaultContext),
		},
		{
			id:       "profile-section-absent-by-default",
			context:  mutationDefaultContext,
			products: mutationProductsFor(debug),
		},
		{
			id:       "json-output-only-when-json",
			context:  jsonFormat,
			products: mutationProductsFor(mutationDefaultContext),
		},
		{
			id:       "json-output-absent-otherwise",
			context:  mutationDefaultContext,
			products: mutationProductsFor(jsonFormat),
		},
	}

	t.Run("covers every gate", func(t *testing.T) {
		for _, gate := range promptaudit.GATES {
			covered := false
			for _, entry := range cases {
				if entry.id == gate.ID {
					covered = true
					break
				}
			}
			if !covered {
				t.Fatalf("gate %s has no counterexample", gate.ID)
			}
		}
	})

	for _, entry := range cases {
		entry := entry
		t.Run(entry.id+" fails when the switch and the prompt disagree", func(t *testing.T) {
			var gate *promptaudit.CapabilityGate
			for index := range promptaudit.GATES {
				if promptaudit.GATES[index].ID == entry.id {
					gate = &promptaudit.GATES[index]
				}
			}
			if gate == nil {
				t.Fatalf("gate %s not found", entry.id)
			}
			if !gate.When(entry.context) {
				t.Fatal("gate should be on for this context")
			}
			products := entry.products
			if entry.edit != nil {
				products = entry.edit(products)
			}
			failures := promptaudit.AssertGate(*gate, products, entry.context)
			if len(failures) == 0 {
				t.Fatal("expected failures")
			}
			for _, failure := range failures {
				if failure.ID != gate.ID {
					t.Fatalf("unexpected failure id: %s", failure.ID)
				}
			}
		})
	}
}

func TestEveryStructuralCheckHasCounterexample(t *testing.T) {
	t.Run("rules-preamble-matches-loader fails when the loader order flips", func(t *testing.T) {
		reversed := []prompt.RuleSource{
			{ID: "userRules:tntrules"},
			{ID: "userRules:memory:global"},
			{ID: "userRules:external:.codex/AGENTS.md"},
		}
		preamble := "your memory files, global instruction files, then .tntrules later"
		failures := promptaudit.AssertRuleSourceOrder(reversed, preamble, promptaudit.RULE_SOURCE_CATEGORIES)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureSourceOrder {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected source-order failure, got %v", failures)
		}
	})

	t.Run("rules-preamble-matches-loader fails when a loaded source is undeclared", func(t *testing.T) {
		sources := []prompt.RuleSource{{ID: "userRules:external:.codex/AGENTS.md"}}
		failures := promptaudit.AssertRuleSourceOrder(sources, "your memory files and nothing else", promptaudit.RULE_SOURCE_CATEGORIES)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailurePreambleMissing {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected preamble-missing failure, got %v", failures)
		}
	})

	t.Run("rules-preamble-matches-loader fails on an unknown source id", func(t *testing.T) {
		failures := promptaudit.AssertRuleSourceOrder([]prompt.RuleSource{{ID: "userRules:mystery"}}, "memory files", promptaudit.RULE_SOURCE_CATEGORIES)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureSourceKind {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected source-kind failure, got %v", failures)
		}
	})

	t.Run("section-id-space fails on an unnamed section and a lost marker", func(t *testing.T) {
		products := mutationProductsFor(mutationDefaultContext)
		withStranger := append([]prompt.SystemMessageSection{}, products.Sections...)
		withStranger = append(withStranger, prompt.SystemMessageSection{Name: "mystery", Text: "x", Volatile: true})
		registryIDs := []string{"base", "headless", "jsonOutput"}
		unnamed := promptaudit.AssertSectionIdSpace(withStranger, registryIDs, []string{"headless", "jsonOutput"})
		found := false
		for _, failure := range unnamed {
			if failure.Kind == promptaudit.FailureSectionID {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected section-id failure, got %v", unnamed)
		}

		missingMarker := promptaudit.AssertSectionIdSpace(products.Sections, registryIDs, []string{"jsonOutput"})
		found = false
		for _, failure := range missingMarker {
			if failure.Kind == promptaudit.FailureMarkerMissing {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected marker-missing failure, got %v", missingMarker)
		}
	})

	t.Run("no-template-residue fails on a placeholder and on stacked blank lines", func(t *testing.T) {
		headless := mutationDefaultContext
		headless.Headless = true
		placeholder := withSectionText(mutationProductsFor(headless), "headless", func(text string) string {
			return text + "\n{{ modified code here }}"
		})
		found := false
		for _, failure := range promptaudit.AssertNoTemplateResidue(placeholder.Sections) {
			if failure.Kind == promptaudit.FailureResidue {
				found = true
			}
		}
		if !found {
			t.Fatal("expected residue failure for placeholder")
		}

		blankRun := withSectionText(mutationProductsFor(mutationDefaultContext), "environment", func(text string) string {
			return text + "\n\n\n"
		})
		found = false
		for _, failure := range promptaudit.AssertNoTemplateResidue(blankRun.Sections) {
			if failure.Kind == promptaudit.FailureResidue {
				found = true
			}
		}
		if !found {
			t.Fatal("expected residue failure for blank run")
		}
	})

	t.Run("prompt-is-english fails on CJK text in a prompt section", func(t *testing.T) {
		broken := withSectionText(mutationProductsFor(mutationDefaultContext), "base", func(text string) string {
			return text + "\nAlways answer in 中文."
		})
		failures := promptaudit.AssertPromptIsEnglish(broken.Sections)
		if len(failures) == 0 {
			t.Fatal("expected language failure")
		}
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureLanguage {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected language failure, got %v", failures)
		}
		if failures[0].Section != "base" {
			t.Fatalf("section = %s, want base", failures[0].Section)
		}
	})

	t.Run("no-duplicate-definition fails when a rule is restated elsewhere", func(t *testing.T) {
		headless := mutationDefaultContext
		headless.Headless = true
		broken := withSectionText(mutationProductsFor(headless), "headless", func(text string) string {
			return text + "\nCheck for an equivalent line first."
		})
		failures := promptaudit.AssertNoDuplicateDefinitions(broken.Sections, promptaudit.CONCEPT_GROUPS)
		found := false
		for _, failure := range failures {
			if failure.Kind == promptaudit.FailureDuplicate {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected duplicate failure, got %v", failures)
		}
		if !strings.Contains(failures[0].Detail, "headless") {
			t.Fatalf("detail should name headless: %s", failures[0].Detail)
		}
	})

	t.Run("skills-tool-coupling fails on a stale prompt name or a missing tool", func(t *testing.T) {
		brokenPrompt := withSectionText(mutationProductsFor(mutationDefaultContext), "base", mutationDropPhrase("Skills tool"))
		renamed := promptaudit.AssertPromptToolCoupling(brokenPrompt, []string{"Skills"}, []string{"Skills"}, "TOOL_NAME: Skills")
		if len(renamed) == 0 {
			t.Fatal("expected coupling failure for stale prompt name")
		}

		missingTool := promptaudit.AssertPromptToolCoupling(mutationProductsFor(mutationDefaultContext), []string{"Bash"}, []string{"Skills"}, "TOOL_NAME: Skills")
		if len(missingTool) == 0 {
			t.Fatal("expected coupling failure for missing tool")
		}

		missingDefinition := promptaudit.AssertPromptToolCoupling(mutationProductsFor(mutationDefaultContext), []string{"Skills"}, []string{"Skills"}, "TOOL_NAME: Bash")
		if len(missingDefinition) == 0 {
			t.Fatal("expected coupling failure for missing definition")
		}
	})
}
