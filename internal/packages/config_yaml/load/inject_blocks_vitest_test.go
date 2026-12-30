// 来源：packages/config-yaml/src/load/injectBlocks.vitest.ts
package load

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

type mockRegistry struct {
	content map[string]string
}

func newMockRegistry() *mockRegistry {
	return &mockRegistry{content: map[string]string{}}
}

func (r *mockRegistry) setContent(id string, content string) {
	r.content[id] = content
}

func (r *mockRegistry) GetContent(id interfaces.PackageIdentifier) (string, error) {
	key := ""
	if id.URIType == interfaces.URITypeFile {
		key = id.FileURI
	} else {
		key = fmt.Sprintf("%s/%s", id.FullSlug.OwnerSlug, id.FullSlug.PackageSlug)
	}
	if content, ok := r.content[key]; ok {
		return content, nil
	}
	return "", fmt.Errorf("Content not found for %s", key)
}

func unrollInjected(t *testing.T, assistant schemas.ConfigYaml, registry *mockRegistry, injectBlocks []interfaces.PackageIdentifier) schemas.AssistantUnrolled {
	t.Helper()
	result := UnrollBlocks(assistant, registry, injectBlocks, nil, nil, nil)
	if result.Config == nil {
		t.Fatalf("result config is nil, errors=%v", result.Errors)
	}
	return *result.Config
}

func listNames(list []any, key string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if s, ok := m[key].(string); ok {
				out = append(out, s)
			} else {
				out = append(out, "")
			}
		} else if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestInjectBlocksWithInputToSecretConversion(t *testing.T) {
	t.Run("converts inputs to secrets in injected model blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Test Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/openai-block.yaml", `
name: OpenAI Block
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    provider: openai
    model: gpt-4
    apiKey: ${{ inputs.openaiKey }}
    apiBase: ${{ inputs.customEndpoint }}
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/openai-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["apiKey"] != "${{ secrets.//openaiKey }}" || model["apiBase"] != "${{ secrets.//customEndpoint }}" ||
			model["name"] != "gpt-4" || model["provider"] != "openai" || model["model"] != "gpt-4" {
			t.Fatalf("model = %#v", model)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.openaiKey") || strings.Contains(string(configStr), "inputs.customEndpoint") {
			t.Fatalf("inputs not converted: %s", configStr)
		}
	})

	t.Run("converts inputs to secrets in injected rule blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Rule Test Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/rules-block.yaml", `
name: Style Rules Block
version: 1.0.0
schema: v1
rules:
  - "Use ${{ inputs.codeStyle }} formatting consistently"
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/rules-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		rules := config["rules"].([]any)
		if len(rules) != 1 {
			t.Fatalf("rules = %#v", rules)
		}
		ruleText := ""
		if s, ok := rules[0].(string); ok {
			ruleText = s
		} else if m, ok := rules[0].(map[string]any); ok {
			ruleText, _ = m["rule"].(string)
		}
		if ruleText != "Use ${{ secrets.//codeStyle }} formatting consistently" {
			t.Fatalf("ruleText = %q", ruleText)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.codeStyle") {
			t.Fatalf("inputs not converted: %s", configStr)
		}
	})

	t.Run("converts inputs to secrets in injected docs blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Docs Test Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/docs-block.yaml", `
name: Dynamic Docs Block
version: 1.0.0
schema: v1
docs:
  - name: project-docs
    startUrl: ${{ inputs.docsBaseUrl }}/api
    rootUrl: ${{ inputs.docsBaseUrl }}
    faviconUrl: ${{ inputs.docsBaseUrl }}/favicon.ico
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/docs-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		docs := config["docs"].([]any)
		if len(docs) != 1 {
			t.Fatalf("docs = %#v", docs)
		}
		doc := docs[0].(map[string]any)
		if doc["startUrl"] != "${{ secrets.//docsBaseUrl }}/api" ||
			doc["rootUrl"] != "${{ secrets.//docsBaseUrl }}" ||
			doc["faviconUrl"] != "${{ secrets.//docsBaseUrl }}/favicon.ico" ||
			doc["name"] != "project-docs" {
			t.Fatalf("doc = %#v", doc)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.docsBaseUrl") {
			t.Fatalf("inputs not converted: %s", configStr)
		}
	})

	t.Run("converts inputs to secrets in injected prompt blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Prompt Test Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/prompt-block.yaml", `
name: Dynamic Prompt Block
version: 1.0.0
schema: v1
prompts:
  - name: custom-prompt
    description: "A customizable prompt"
    prompt: "You are a ${{ inputs.roleType }} assistant. Use ${{ inputs.responseStyle }} responses."
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/prompt-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		prompts := config["prompts"].([]any)
		if len(prompts) != 1 {
			t.Fatalf("prompts = %#v", prompts)
		}
		prompt := prompts[0].(map[string]any)
		if prompt["prompt"] != "You are a ${{ secrets.//roleType }} assistant. Use ${{ secrets.//responseStyle }} responses." ||
			prompt["name"] != "custom-prompt" || prompt["description"] != "A customizable prompt" {
			t.Fatalf("prompt = %#v", prompt)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.roleType") || strings.Contains(string(configStr), "inputs.responseStyle") {
			t.Fatalf("inputs not converted: %s", configStr)
		}
	})

	t.Run("handles multiple injected blocks of different types", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Multi-Block Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/model-block.yaml", `
name: API Model Block
version: 1.0.0
schema: v1
models:
  - name: custom-api
    provider: openai
    model: ${{ inputs.modelName }}
    apiKey: ${{ inputs.apiKey }}
`)
		registry.setContent("file:///test/rules-block.yaml", `
name: Dynamic Rules Block
version: 1.0.0
schema: v1
rules:
  - "Follow ${{ inputs.codingStandard }} conventions"
`)
		modelBlockID := interfaces.FilePackageIdentifier("file:///test/model-block.yaml")
		rulesBlockID := interfaces.FilePackageIdentifier("file:///test/rules-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{modelBlockID, rulesBlockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["model"] != "${{ secrets.//modelName }}" || model["apiKey"] != "${{ secrets.//apiKey }}" {
			t.Fatalf("model = %#v", model)
		}
		rules := config["rules"].([]any)
		if len(rules) != 1 {
			t.Fatalf("rules = %#v", rules)
		}
		ruleText := ""
		if s, ok := rules[0].(string); ok {
			ruleText = s
		} else if m, ok := rules[0].(map[string]any); ok {
			ruleText, _ = m["rule"].(string)
		}
		if ruleText != "Follow ${{ secrets.//codingStandard }} conventions" {
			t.Fatalf("ruleText = %q", ruleText)
		}
		configStr, _ := json.Marshal(config)
		for _, unwanted := range []string{"inputs.modelName", "inputs.apiKey", "inputs.codingStandard"} {
			if strings.Contains(string(configStr), unwanted) {
				t.Fatalf("still contains %s: %s", unwanted, configStr)
			}
		}
	})

	t.Run("handles blocks with no template variables", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Static Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/static-block.yaml", `
name: Static Block
version: 1.0.0
schema: v1
models:
  - name: static-model
    provider: ollama
    model: llama3.1
    defaultCompletionOptions:
      temperature: 0.5
      stream: false
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/static-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["name"] != "static-model" || model["provider"] != "ollama" || model["model"] != "llama3.1" {
			t.Fatalf("model = %#v", model)
		}
		options := model["defaultCompletionOptions"].(map[string]any)
		if options["temperature"] != float64(0.5) || options["stream"] != false {
			t.Fatalf("options = %#v", options)
		}
	})

	t.Run("preserves non-input template variables", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Mixed Variables Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/mixed-block.yaml", `
name: Mixed Variables Block
version: 1.0.0
schema: v1
rules:
  - "Input: ${{ inputs.userSetting }} | Secret: ${{ secrets.apiKey }} | Config: ${{ continue.workspaceRoot }}"
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/mixed-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		rules := config["rules"].([]any)
		if len(rules) != 1 {
			t.Fatalf("rules = %#v", rules)
		}
		ruleText := ""
		if s, ok := rules[0].(string); ok {
			ruleText = s
		} else if m, ok := rules[0].(map[string]any); ok {
			ruleText, _ = m["rule"].(string)
		}
		want := "Input: ${{ secrets.//userSetting }} | Secret: ${{ secrets.//apiKey }} | Config: ${{ continue.workspaceRoot }}"
		if ruleText != want {
			t.Fatalf("ruleText = %q", ruleText)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.userSetting") || !strings.Contains(string(configStr), "secrets.//apiKey") || !strings.Contains(string(configStr), "continue.workspaceRoot") {
			t.Fatalf("configStr = %s", configStr)
		}
	})

	t.Run("adds source file information to injected blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Source Test Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/source-block.yaml", `
name: Source Block
version: 1.0.0
schema: v1
rules:
  - name: custom-rule
    rule: "Always add type hints with ${{ inputs.typeStyle }}"
    description: "Enforce type hints for better code clarity"
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/source-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		rules := config["rules"].([]any)
		if len(rules) != 1 {
			t.Fatalf("rules = %#v", rules)
		}
		rule := rules[0].(map[string]any)
		if rule["name"] != "custom-rule" ||
			rule["rule"] != "Always add type hints with ${{ secrets.//typeStyle }}" ||
			rule["description"] != "Enforce type hints for better code clarity" ||
			rule["sourceFile"] != "file:///test/source-block.yaml" {
			t.Fatalf("rule = %#v", rule)
		}
		configStr, _ := json.Marshal(config)
		if strings.Contains(string(configStr), "inputs.typeStyle") {
			t.Fatalf("inputs not converted: %s", configStr)
		}
	})

	t.Run("handles complex nested input variables", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Nested Variables Assistant", "version": "1.0.0"}
		registry.setContent("file:///test/nested-block.yaml", `
name: Nested Variables Block
version: 1.0.0
schema: v1
rules:
  - "Database config: host=${{ inputs.db.host }};port=${{ inputs.db.port }};user=${{ inputs.db.user }}"
`)
		blockID := interfaces.FilePackageIdentifier("file:///test/nested-block.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		rules := config["rules"].([]any)
		if len(rules) != 1 {
			t.Fatalf("rules = %#v", rules)
		}
		ruleText := ""
		if s, ok := rules[0].(string); ok {
			ruleText = s
		} else if m, ok := rules[0].(map[string]any); ok {
			ruleText, _ = m["rule"].(string)
		}
		want := "Database config: host=${{ secrets.//db.host }};port=${{ secrets.//db.port }};user=${{ secrets.//db.user }}"
		if ruleText != want {
			t.Fatalf("ruleText = %q", ruleText)
		}
		configStr, _ := json.Marshal(config)
		for _, unwanted := range []string{"inputs.db.host", "inputs.db.port", "inputs.db.user"} {
			if strings.Contains(string(configStr), unwanted) {
				t.Fatalf("still contains %s", unwanted)
			}
		}
	})

	t.Run("converts secrets in injected slug blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "FQSN Test Assistant", "version": "1.0.0"}
		registry.setContent("anthropic/claude-sonnet", `
name: Anthropic Claude Model
version: 1.0.0
schema: v1
models:
  - name: claude-sonnet
    provider: anthropic
    model: claude-sonnet-4-20250514
    apiKey: ${{ secrets.ANTHROPIC_API_KEY }}
`)
		blockID := interfaces.SlugPackageIdentifier("anthropic", "claude-sonnet", "latest")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["apiKey"] != "${{ secrets.anthropic/claude-sonnet/ANTHROPIC_API_KEY }}" ||
			model["name"] != "claude-sonnet" || model["provider"] != "anthropic" || model["model"] != "claude-sonnet-4-20250514" {
			t.Fatalf("model = %#v", model)
		}
	})

	t.Run("converts secrets in injected file blocks", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "File FQSN Test Assistant", "version": "1.0.0"}
		registry.setContent("/path/to/local-model.yaml", `
name: Local Model
version: 1.0.0
schema: v1
models:
  - name: local-model
    provider: openai
    model: gpt-4
    apiKey: ${{ secrets.OPENAI_API_KEY }}
`)
		blockID := interfaces.FilePackageIdentifier("/path/to/local-model.yaml")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["apiKey"] != "${{ secrets.//OPENAI_API_KEY }}" {
			t.Fatalf("apiKey = %v", model["apiKey"])
		}
	})

	t.Run("converts both inputs and secrets to proper FQSNs", func(t *testing.T) {
		registry := newMockRegistry()
		assistant := schemas.ConfigYaml{"name": "Mixed Template Test Assistant", "version": "1.0.0"}
		registry.setContent("myorg/mixed-model", `
name: Mixed Model
version: 1.0.0
schema: v1
models:
  - name: mixed-model
    provider: openai
    model: ${{ inputs.modelName }}
    apiKey: ${{ secrets.API_KEY }}
    apiBase: ${{ inputs.apiBase }}
`)
		blockID := interfaces.SlugPackageIdentifier("myorg", "mixed-model", "1.0.0")
		config := unrollInjected(t, assistant, registry, []interfaces.PackageIdentifier{blockID})

		models := config["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		model := models[0].(map[string]any)
		if model["model"] != "${{ secrets.myorg/mixed-model/modelName }}" ||
			model["apiKey"] != "${{ secrets.myorg/mixed-model/API_KEY }}" ||
			model["apiBase"] != "${{ secrets.myorg/mixed-model/apiBase }}" {
			t.Fatalf("model = %#v", model)
		}
	})
}
