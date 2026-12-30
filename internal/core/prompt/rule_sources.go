// CLI 与宿主共享的分层规则来源：外部用户级规则、项目文档、.tntrules、
// AGENTS.local.md、--rule、config.yaml 规则、.tnt/rules markdown 规则、RTK 指引。
// 需要服务容器或插件加载器的输入通过回调端口注入，保持顺序与 RULES_PREAMBLE 一致。
//
// 来源：core/prompt/ruleSources.ts
package prompt

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RuleObject 是 .tnt/rules markdown 规则。
type RuleObject struct {
	Rule       string
	Name       string
	SourceFile string
}

// SharedRuleOptions 是 CollectSharedRuleSources 的输入端口。
type SharedRuleOptions struct {
	Cwd             string
	Home            string
	LeadingSources  []RuleSource
	TrailingSources []RuleSource
	AdditionalRules []string
	ProcessRule     func(spec string) (string, error)
	ConfigYamlRules func() ([]string, error)
	MarkdownRules   func() []RuleObject
	RtkGuidance     *string
}

// CollectSharedRuleSources 收集共享规则来源，顺序与 RULES_PREAMBLE 一致。
func CollectSharedRuleSources(options SharedRuleOptions) []RuleSource {
	cwd := options.Cwd
	sources := make([]RuleSource, 0, len(options.LeadingSources)+8)
	sources = append(sources, options.LeadingSources...)

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				util.SessionLog.Warn("common.agentConfigReadFailed", map[string]any{"error": recovered})
			}
		}()
		home := options.Home
		for _, source := range LoadGlobalExternalRules(home) {
			sources = append(sources, RuleSource{ID: source.ID, Text: source.Text})
		}
	}()

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				util.SessionLog.Warn("common.agentConfigReadFailed", map[string]any{"error": recovered})
			}
		}()
		if cwd != "" {
			for _, doc := range LoadProjectDocs(cwd) {
				sources = append(sources, RuleSource{
					ID:   "userRules:agent:" + doc.Label,
					Text: doc.Text,
				})
			}

			tntRulesPath := filepath.Join(cwd, ".tntrules")
			if _, err := os.Stat(tntRulesPath); err == nil {
				sources = append(sources, RuleSource{
					ID:   "userRules:tntrules",
					Text: "Rules from .tntrules:\n" + LoadInstructionFile(tntRulesPath, cwd),
				})
			}

			localPath := filepath.Join(cwd, "AGENTS.local.md")
			if _, err := os.Stat(localPath); err == nil {
				sources = append(sources, RuleSource{
					ID:   "userRules:agent-local",
					Text: "Rules from AGENTS.local.md, which is not committed:\n" + LoadInstructionFile(localPath, cwd),
				})
			}
		}
	}()

	if len(options.AdditionalRules) > 0 && options.ProcessRule != nil {
		for index, rule := range options.AdditionalRules {
			processed, err := options.ProcessRule(rule)
			if err != nil {
				util.SessionLog.Warn("common.ruleProcessFailed", map[string]any{"error": err})
				continue
			}
			sources = append(sources, RuleSource{
				ID:   "userRules:cli:" + strconv.Itoa(index),
				Text: processed,
			})
		}
	}

	processedRules := make([]string, 0)
	for _, source := range sources {
		if strings.HasPrefix(source.ID, "userRules:cli:") {
			processedRules = append(processedRules, source.Text)
		}
	}
	if options.ConfigYamlRules != nil {
		if rules, err := options.ConfigYamlRules(); err == nil {
			for _, rule := range rules {
				if rule == "" {
					continue
				}
				sources = append(sources, RuleSource{
					ID:   "userRules:config:" + strconv.Itoa(len(processedRules)),
					Text: rule,
				})
				processedRules = append(processedRules, rule)
			}
		}
	}

	existingRules := make(map[string]struct{}, len(processedRules))
	for _, rule := range processedRules {
		existingRules[rule] = struct{}{}
	}
	seenIDs := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		seenIDs[source.ID] = struct{}{}
	}
	if options.MarkdownRules != nil {
		for index, rule := range options.MarkdownRules() {
			if _, exists := existingRules[rule.Rule]; exists {
				continue
			}
			existingRules[rule.Rule] = struct{}{}
			relative := ""
			if rule.SourceFile != "" {
				if rel, err := filepath.Rel(cwd, rule.SourceFile); err == nil {
					relative = rel
				}
			}
			suffix := relative
			if suffix == "" {
				suffix = rule.Name
			}
			if suffix == "" {
				suffix = strconv.Itoa(index)
			}
			id := "userRules:rule:" + suffix
			if _, dup := seenIDs[id]; dup {
				id = id + "#" + strconv.Itoa(index)
			}
			seenIDs[id] = struct{}{}
			sources = append(sources, RuleSource{ID: id, Text: rule.Rule})
		}
	}

	if options.RtkGuidance != nil && *options.RtkGuidance != "" {
		texts := make([]string, 0, len(sources))
		for _, source := range sources {
			texts = append(texts, source.Text)
		}
		if !HasRtkGuidance(texts) {
			sources = append(sources, RuleSource{ID: "userRules:rtk-guidance", Text: *options.RtkGuidance})
		}
	}

	sources = append(sources, options.TrailingSources...)
	filtered := make([]RuleSource, 0, len(sources))
	for _, source := range sources {
		if source.Text != "" {
			filtered = append(filtered, source)
		}
	}
	return filtered
}
