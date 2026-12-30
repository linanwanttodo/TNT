// 模型目录测试：角色去重、settings 模型密钥隐藏、宿主字段暴露。
//
// 来源：core/config/modelCatalog.vitest.ts
package config

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func fakeLlm(overrides func(*ModelInstance)) *ModelInstance {
	llm := &ModelInstance{
		ProviderName:           "deepseek",
		UnderlyingProviderName: "deepseek",
		Model:                  "deepseek-chat",
		Title:                  "deepseek",
		APIKey:                 "sk-secret",
		APIBase:                "https://api.deepseek.com",
		SourceFile:             "config.yaml",
		Roles:                  []string{"chat"},
		Capabilities:           &core.ModelCapability{},
		CompletionOptions:      &core.BaseCompletionOptions{},
		RequestOptions:         &core.RequestOptions{},
		PromptTemplates:        map[string]core.PromptTemplate{},
		ConfigurationStatus:    "ok",
	}
	if overrides != nil {
		overrides(llm)
	}
	return llm
}

func TestKeepsOneEntryPerModelAndCarriesEveryRole(t *testing.T) {
	shared := fakeLlm(func(m *ModelInstance) { m.Title = "shared" })
	onlyApply := fakeLlm(func(m *ModelInstance) {
		m.Title = "apply-only"
		m.Roles = []string{"apply"}
	})
	catalog := SerializedModelCatalog(map[string][]*ModelInstance{
		"chat":  {shared},
		"apply": {shared, onlyApply},
	})
	if len(catalog) != 2 || catalog[0].Title != "shared" || catalog[1].Title != "apply-only" {
		t.Fatalf("unexpected catalog titles: %+v", catalog)
	}
	deduped := DedupeRoleModels(map[string][]*ModelInstance{
		"chat": {shared},
		"edit": {shared},
	})
	if len(deduped) != 1 || deduped[0] != shared {
		t.Fatalf("dedupe failed: %v", deduped)
	}
}

func TestNeverShipsSettingsModelResolvedKeyToWebview(t *testing.T) {
	settingsModel := fakeLlm(func(m *ModelInstance) {
		m.Title = "added"
		m.SourceFile = "settings.json"
	})
	configModel := fakeLlm(func(m *ModelInstance) { m.Title = "from-yaml" })
	catalog := SerializedModelCatalog(map[string][]*ModelInstance{
		"chat": {settingsModel, configModel},
	})
	var added, fromYaml *core.ModelDescription
	for i := range catalog {
		switch catalog[i].Title {
		case "added":
			added = &catalog[i]
		case "from-yaml":
			fromYaml = &catalog[i]
		}
	}
	if added == nil || fromYaml == nil {
		t.Fatalf("missing catalog entries: %+v", catalog)
	}
	if added.APIKey != "" {
		t.Fatalf("settings apiKey leaked: %q", added.APIKey)
	}
	if added.HasAPIKey == nil || !*added.HasAPIKey {
		t.Fatalf("hasApiKey must be true")
	}
	if fromYaml.APIKey != "sk-secret" {
		t.Fatalf("config model apiKey changed: %q", fromYaml.APIKey)
	}
}

func TestHostDescriptionsExposeLiveFieldsForRoleScopedTools(t *testing.T) {
	llm := fakeLlm(func(m *ModelInstance) {
		m.Title = "deepseek"
		m.ContextLength = 128_000
	})
	descriptions := ConfiguredModelDescriptions(map[string][]*ModelInstance{
		"chat": {llm},
		"edit": {llm},
	})
	if len(descriptions) != 1 {
		t.Fatalf("expected 1 description, got %d", len(descriptions))
	}
	d := descriptions[0]
	if d.Title != "deepseek" || d.Provider != "deepseek" || d.APIKey != "sk-secret" {
		t.Fatalf("unexpected description: %+v", d)
	}
}
