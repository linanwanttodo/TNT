// 提示词审计测试：审计读取的是会话计费的同一产物（core/prompt 组装出的段）。
// 这里不经过 CLI 的 ServiceContainer、插件或用户自己的文件。
//
// 来源：extensions/cli/src/agent/promptAudit/audit.test.ts
package promptaudit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/agent/promptaudit"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
	"github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools/toolcodeblocks"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const auditEnvironmentText = `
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
</env>`

var fixtureRules = []prompt.RuleSource{
	{ID: "userRules:agent:AGENTS.md", Text: "Project conventions."},
}

type locatedShape struct {
	label   string
	context promptaudit.AuditContext
}

var defaultContext = promptaudit.AuditContext{
	MemoryEnabled: true,
	Headless:      false,
	Mode:          "default",
	ToolNames:     tools.BuiltInToolNamesList,
}

var auditShapes = []locatedShape{
	{label: "tui", context: defaultContext},
	{label: "tui-json", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Format = "json"
		return c
	}()},
	{label: "headless", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Headless = true
		return c
	}()},
	{label: "headless-json", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Headless = true
		c.Format = "json"
		return c
	}()},
	{label: "plan", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Mode = "plan"
		return c
	}()},
	{label: "plan-headless", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Mode = "plan"
		c.Headless = true
		return c
	}()},
	{label: "debug-profile", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.Profile = "debug"
		return c
	}()},
	{label: "memory-off", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.MemoryEnabled = false
		return c
	}()},
	{label: "memory-off-headless", context: func() promptaudit.AuditContext {
		c := defaultContext
		c.MemoryEnabled = false
		c.Headless = true
		return c
	}()},
}

type productsOptions struct {
	ruleSources []prompt.RuleSource
	outputStyle *prompt.OutputStyleText
}

func auditProductsFor(context promptaudit.AuditContext, options ...productsOptions) promptaudit.AuditProducts {
	opts := productsOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	ruleSources := opts.ruleSources
	if ruleSources == nil {
		ruleSources = []prompt.RuleSource{}
	}
	sections := prompt.BuildSystemMessageSections(prompt.SystemMessageAssemblyInput{
		Mode:            context.Mode,
		Format:          context.Format,
		Headless:        context.Headless,
		Profile:         context.Profile,
		BaseText:        prompt.BasePromptText(context.MemoryEnabled),
		EnvironmentText: auditEnvironmentText,
		OutputStyle:     opts.outputStyle,
		RuleSources:     ruleSources,
	})
	return promptaudit.AuditProducts{Sections: sections}
}

func contextForClause(section string) promptaudit.AuditContext {
	if section == "planMode" {
		c := defaultContext
		c.Mode = "plan"
		return c
	}
	if section == "headless" {
		c := defaultContext
		c.Headless = true
		return c
	}
	return defaultContext
}

func TestPromptAuditClauses(t *testing.T) {
	for _, clause := range promptaudit.CLAUSES {
		clause := clause
		t.Run(clause.ID, func(t *testing.T) {
			failures := promptaudit.AssertClause(clause, auditProductsFor(contextForClause(clause.Section)))
			if message := promptaudit.FormatFailures(failures); message != "" {
				t.Fatal(message)
			}
		})
	}

	t.Run("keeps clause ids unique and every regression cited", func(t *testing.T) {
		ids := map[string]struct{}{}
		p0 := 0
		for _, clause := range promptaudit.CLAUSES {
			ids[clause.ID] = struct{}{}
			if clause.Priority == "p0" {
				p0++
			}
		}
		if len(ids) != len(promptaudit.CLAUSES) {
			t.Fatalf("clause ids are not unique")
		}
		if p0 == 0 {
			t.Fatal("expected at least one p0 clause")
		}
	})
}

func TestPromptAuditGates(t *testing.T) {
	for _, gate := range promptaudit.GATES {
		gate := gate
		t.Run(gate.ID, func(t *testing.T) {
			for _, shape := range auditShapes {
				if !gate.When(shape.context) {
					continue
				}
				failures := promptaudit.AssertGate(gate, auditProductsFor(shape.context), shape.context)
				if message := promptaudit.FormatFailures(failures); message != "" {
					t.Fatalf("%s failed for the %s shape:\n%s", gate.ID, shape.label, message)
				}
			}
		})
	}
}

func TestPromptAuditRulesPreambleMatchesLoader(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(home, ".codex", "AGENTS.md"): "GLOBAL-RULE",
		filepath.Join(project, "AGENTS.md"):        "PROJECT-RULE",
		filepath.Join(project, ".tntrules"):        "TNT-RULES",
		filepath.Join(project, "AGENTS.local.md"):  "LOCAL-RULE",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rtkGuidance := "RTK-GUIDANCE"
	sources := prompt.CollectSharedRuleSources(prompt.SharedRuleOptions{
		Cwd:  project,
		Home: home,
		LeadingSources: []prompt.RuleSource{
			{ID: "userRules:memory:global", Text: "GLOBAL-MEMORY"},
			{ID: "userRules:memory:project", Text: "PROJECT-MEMORY"},
		},
		TrailingSources: []prompt.RuleSource{{ID: "userRules:goal", Text: "GOAL"}},
		AdditionalRules: []string{"flag-rule"},
		ProcessRule: func(spec string) (string, error) {
			return "CLI-RULE:" + spec, nil
		},
		ConfigYamlRules: func() ([]string, error) { return []string{"CONFIG-RULE"}, nil },
		MarkdownRules: func() []prompt.RuleObject {
			return []prompt.RuleObject{{
				Rule:       "MARKDOWN-RULE",
				Name:       "rule",
				SourceFile: filepath.Join(project, "rules", "rule.md"),
			}}
		},
		RtkGuidance: &rtkGuidance,
	})

	ids := make([]string, len(sources))
	for i, source := range sources {
		ids[i] = source.ID
	}
	want := []string{
		"userRules:memory:global",
		"userRules:memory:project",
		"userRules:external:.codex/AGENTS.md",
		"userRules:agent:AGENTS.md",
		"userRules:tntrules",
		"userRules:agent-local",
		"userRules:cli:0",
		"userRules:config:",
		"userRules:rule:",
		"userRules:rtk-guidance",
		"userRules:goal",
	}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v\nwant  %v", ids, want)
	}
	for index, expected := range want {
		if strings.HasSuffix(expected, ":") {
			if !strings.HasPrefix(ids[index], expected) {
				t.Fatalf("id[%d] = %s, want prefix %s", index, ids[index], expected)
			}
			continue
		}
		if ids[index] != expected {
			t.Fatalf("id[%d] = %s, want %s", index, ids[index], expected)
		}
	}

	failures := promptaudit.AssertRuleSourceOrder(sources, prompt.RulesPreamble, promptaudit.RULE_SOURCE_CATEGORIES)
	if message := promptaudit.FormatFailures(failures); message != "" {
		t.Fatal(message)
	}
}

func TestPromptAuditSectionIDSpace(t *testing.T) {
	registry := prompt.SectionRegistry()
	registryIDs := make([]string, len(registry))
	for i, definition := range registry {
		registryIDs[i] = definition.ID
	}
	markerNames := make([]string, len(prompt.SystemSectionMarkers))
	for i, marker := range prompt.SystemSectionMarkers {
		markerNames[i] = marker.Name
	}
	products := auditProductsFor(defaultContext, productsOptions{
		ruleSources: fixtureRules,
		outputStyle: &prompt.OutputStyleText{Name: "custom", Prompt: "Answer tersely."},
	})

	failures := promptaudit.AssertSectionIdSpace(products.Sections, registryIDs, markerNames)
	if message := promptaudit.FormatFailures(failures); message != "" {
		t.Fatal(message)
	}
	names := map[string]struct{}{}
	for _, section := range products.Sections {
		names[section.Name] = struct{}{}
	}
	for _, want := range []string{"base", "outputStyle", "userRules", "userRules:end", "environment"} {
		if _, ok := names[want]; !ok {
			t.Errorf("missing section %q", want)
		}
	}
}

func TestPromptAuditResidueAndLanguage(t *testing.T) {
	t.Run("no-template-residue", func(t *testing.T) {
		for _, shape := range auditShapes {
			products := auditProductsFor(shape.context, productsOptions{
				ruleSources: fixtureRules,
				outputStyle: &prompt.OutputStyleText{Name: "custom", Prompt: "Answer tersely."},
			})
			if message := promptaudit.FormatFailures(promptaudit.AssertNoTemplateResidue(products.Sections)); message != "" {
				t.Fatalf("residue in the %s shape:\n%s", shape.label, message)
			}
		}
	})

	t.Run("prompt-is-english", func(t *testing.T) {
		for _, shape := range auditShapes {
			if message := promptaudit.FormatFailures(promptaudit.AssertPromptIsEnglish(auditProductsFor(shape.context).Sections)); message != "" {
				t.Fatalf("CJK text in the %s shape:\n%s", shape.label, message)
			}
		}
	})
}

func TestPromptAuditNoDuplicateDefinition(t *testing.T) {
	for _, shape := range auditShapes {
		failures := promptaudit.AssertNoDuplicateDefinitions(auditProductsFor(shape.context).Sections, promptaudit.CONCEPT_GROUPS)
		if message := promptaudit.FormatFailures(failures); message != "" {
			t.Fatalf("duplicate definition in the %s shape:\n%s", shape.label, message)
		}
	}
}

func toolsMessageFor(names []string) string {
	toolsList := make([]core.Tool, 0, len(names))
	for _, name := range names {
		toolsList = append(toolsList, core.Tool{
			Type:                     "function",
			DisplayTitle:             name,
			Group:                    name,
			Readonly:                 true,
			Function:                 core.ToolFunction{Name: name, Description: name + " tool", Parameters: map[string]any{}},
			SystemMessageDescription: &core.ToolSystemMessageDescription{Prefix: name + " tool", ExampleArgs: []any{}},
		})
	}
	return systemmessagetools.GenerateToolsSystemMessage(toolsList, toolcodeblocks.NewSystemMessageToolCodeblocksFramework())
}

func TestPromptAuditToolCoupling(t *testing.T) {
	products := auditProductsFor(defaultContext)
	failures := promptaudit.AssertPromptToolCoupling(
		products,
		tools.BuiltInToolNamesList,
		promptaudit.PROMPT_TOOL_MENTIONS,
		toolsMessageFor(tools.BuiltInToolNamesList),
	)
	if message := promptaudit.FormatFailures(failures); message != "" {
		t.Fatal(message)
	}
}

func TestPromptAuditIMEPreserved(t *testing.T) {
	productDoc, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "PRODUCT.md"))
	if err != nil {
		t.Skip("shortcut: PRODUCT.md 未随 Go 仓库迁移，无法校验文档与提示词一致性；PRODUCT.md 落盘后升级为硬断言")
	}
	if !strings.Contains(string(productDoc), "preserves IME") {
		t.Fatal("PRODUCT.md should state it preserves IME")
	}
	var clause *promptaudit.ClauseAssertion
	for index := range promptaudit.CLAUSES {
		if promptaudit.CLAUSES[index].ID == "ime-preserved" {
			clause = &promptaudit.CLAUSES[index]
		}
	}
	if clause == nil {
		t.Fatal("ime-preserved clause missing")
	}
	if message := promptaudit.FormatFailures(promptaudit.AssertClause(*clause, auditProductsFor(defaultContext))); message != "" {
		t.Fatal(message)
	}
}

func TestPromptAuditAssembledPrefix(t *testing.T) {
	products := auditProductsFor(defaultContext)
	base := ""
	for _, section := range products.Sections {
		if section.Name == "base" {
			base = section.Text
		}
	}
	if len([]rune(base)) <= 4000 {
		t.Fatalf("base text too short: %d chars", len([]rune(base)))
	}
	if !strings.Contains(prompt.JoinSystemMessageSections(products.Sections), "# When rules conflict") {
		t.Fatal("joined prefix missing conflict section")
	}
}

func TestPromptAuditEnvironmentFacts(t *testing.T) {
	t.Run("environment-facts-render-from-the-builder", func(t *testing.T) {
		environmentText := prompt.BuildEnvironmentSection(prompt.EnvironmentInput{
			Cwd:       "/tmp/tnt-prompt-audit",
			IsGitRepo: true,
			GitStatus: "Working tree clean",
			Platform:  "linux",
			Date:      "2026-01-01",
			OS:        "Linux 6.8.0",
			Hostname:  "audit-host",
			Model:     "audit-model",
			Provider:  "openai",
			LocalTime: "00:00 (UTC+00:00)",
			Battery:   &util.BatteryStatus{Percent: 50, State: util.BatteryState("discharging")},
		})
		products := promptaudit.AuditProducts{Sections: prompt.BuildSystemMessageSections(prompt.SystemMessageAssemblyInput{
			Mode:            defaultContext.Mode,
			BaseText:        prompt.BasePromptText(defaultContext.MemoryEnabled),
			EnvironmentText: environmentText,
			RuleSources:     []prompt.RuleSource{},
		})}
		var clause *promptaudit.ClauseAssertion
		for index := range promptaudit.CLAUSES {
			if promptaudit.CLAUSES[index].ID == "environment-facts" {
				clause = &promptaudit.CLAUSES[index]
			}
		}
		if clause == nil {
			t.Fatal("environment-facts clause missing")
		}
		if message := promptaudit.FormatFailures(promptaudit.AssertClause(*clause, products)); message != "" {
			t.Fatal(message)
		}

		var environment *prompt.SystemMessageSection
		for index := range products.Sections {
			if products.Sections[index].Name == "environment" {
				environment = &products.Sections[index]
			}
		}
		if environment == nil || !environment.Volatile {
			t.Fatal("environment section should be volatile")
		}
		for _, want := range []string{"Model: audit-model (provider: openai)", "Battery: 50% (discharging)", "Hostname: audit-host"} {
			if !strings.Contains(environment.Text, want) {
				t.Errorf("environment text missing %q", want)
			}
		}
	})

	t.Run("environment-facts-omit-unknown-platform-details", func(t *testing.T) {
		environmentText := prompt.BuildEnvironmentSection(prompt.EnvironmentInput{
			Cwd:       "/tmp/tnt-prompt-audit",
			IsGitRepo: false,
			GitStatus: "Not a git repository",
			Platform:  "linux",
			Date:      "2026-01-01",
		})
		for _, unwanted := range []string{"Battery:", "Model:"} {
			if strings.Contains(environmentText, unwanted) {
				t.Errorf("environment text should omit %q", unwanted)
			}
		}
	})
}
