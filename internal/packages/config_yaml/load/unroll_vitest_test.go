// 来源：packages/config-yaml/src/load/unroll.vitest.ts
package load

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
)

func TestParseMarkdownRuleOrAssistantUnrolled(t *testing.T) {
	t.Run("parses valid YAML content", func(t *testing.T) {
		mockID := interfaces.FilePackageIdentifier("./foo/bar.yaml")
		yamlContent := `
name: Test Agent
version: 1.0.0
 
models:
  - name: model
    model: modelname
    provider: ollama
`
		result, err := ParseMarkdownRuleOrAssistantUnrolled(yamlContent, mockID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result["name"] != "Test Agent" || result["version"] != "1.0.0" {
			t.Fatalf("result = %#v", result)
		}
		models, _ := result["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("models = %#v", models)
		}
		if models[0].(map[string]any)["name"] != "model" {
			t.Fatalf("model = %#v", models[0])
		}
	})

	t.Run("parses markdown rule content", func(t *testing.T) {
		mockID := interfaces.FilePackageIdentifier("./foo/bar.md")
		markdownContent := `
---
name: rulename
description: my rule description
---
This is the rule 
`
		result, err := ParseMarkdownRuleOrAssistantUnrolled(markdownContent, mockID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := result["name"]; !ok {
			t.Fatal("missing name")
		}
		if _, ok := result["version"]; !ok {
			t.Fatal("missing version")
		}
		rules, ok := result["rules"].([]any)
		if !ok || len(rules) != 1 {
			t.Fatalf("rules = %#v", result["rules"])
		}
		rule, _ := rules[0].(map[string]any)
		if rule["name"] != "rulename" || rule["description"] != "my rule description" || rule["rule"] != "This is the rule" {
			t.Fatalf("rule = %#v", rule)
		}
		if _, hasGlobs := rule["globs"]; hasGlobs {
			t.Fatalf("globs should be nil: %#v", rule["globs"])
		}
	})

	t.Run("throws for invalid content in yaml file", func(t *testing.T) {
		mockID := interfaces.FilePackageIdentifier("./foo/bar.yaml")
		invalidContent := `
name: Test Agent
version: 1.0.0
 
model: # should be models
  - name: model
    model: modelname
    provider: ollama
`
		if _, err := ParseMarkdownRuleOrAssistantUnrolled(invalidContent, mockID); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("every non-YAML file is a rule", func(t *testing.T) {
		mockID := interfaces.FilePackageIdentifier("file:///foo/bar")
		dubiousContent := "This is not \nproper #YAML#"
		result, err := ParseMarkdownRuleOrAssistantUnrolled(dubiousContent, mockID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		rules, ok := result["rules"].([]any)
		if !ok || len(rules) != 1 {
			t.Fatalf("rules = %#v", result["rules"])
		}
		rule := rules[0].(map[string]any)
		if rule["name"] != "foo/bar" {
			t.Fatalf("rule name = %v", rule["name"])
		}
		if _, hasGlobs := rule["globs"]; hasGlobs {
			t.Fatalf("globs should be nil")
		}
		if rule["rule"] != dubiousContent {
			t.Fatalf("rule = %q", rule["rule"])
		}
	})
}

func TestReplaceInputsWithSecrets(t *testing.T) {
	t.Run("replaces single input", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  value: ${{ inputs.apiKey }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		if !strings.Contains(result, "${{ secrets.apiKey }}") || strings.Contains(result, "${{ inputs.apiKey }}") {
			t.Fatalf("result = %s", result)
		}
	})

	t.Run("replaces multiple inputs", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  apiKey: ${{ inputs.apiKey }}
  dbPassword: ${{ inputs.dbPassword }}
  endpoint: ${{ inputs.endpoint }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, name := range []string{"apiKey", "dbPassword", "endpoint"} {
			if !strings.Contains(result, "${{ secrets."+name+" }}") || strings.Contains(result, "${{ inputs."+name+" }}") {
				t.Fatalf("missing replacement for %s: %s", name, result)
			}
		}
	})

	t.Run("leaves secrets template variables unchanged", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  apiKey: ${{ secrets.existingSecret }}
  dbPassword: ${{ inputs.dbPassword }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		if !strings.Contains(result, "${{ secrets.existingSecret }}") || !strings.Contains(result, "${{ secrets.dbPassword }}") || strings.Contains(result, "${{ inputs.dbPassword }}") {
			t.Fatalf("result = %s", result)
		}
	})

	t.Run("leaves other template variables unchanged", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  apiKey: ${{ inputs.apiKey }}
  environment: ${{ continue.environment }}
  customVar: ${{ other.variable }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, want := range []string{"${{ secrets.apiKey }}", "${{ continue.environment }}", "${{ other.variable }}"} {
			if !strings.Contains(result, want) {
				t.Fatalf("missing %q in %s", want, result)
			}
		}
		if strings.Contains(result, "${{ inputs.apiKey }}") {
			t.Fatalf("input not replaced")
		}
	})

	t.Run("no input template variables", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  staticValue: "hello world"
  secretValue: ${{ secrets.mySecret }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		if result != yamlContent {
			t.Fatalf("result changed: %s", result)
		}
	})

	t.Run("empty string", func(t *testing.T) {
		if result := ReplaceInputsWithSecrets(""); result != "" {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("whitespace in template variables", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  value1: ${{  inputs.apiKey  }}
  value2: ${{` + "\tinputs.tabbed\t" + `}}
  value3: ${{
  inputs.multiline  
}}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, want := range []string{"${{ secrets.apiKey }}", "${{ secrets.tabbed }}", "${{ secrets.multiline }}"} {
			if !strings.Contains(result, want) {
				t.Fatalf("missing %q in %s", want, result)
			}
		}
		for _, unwanted := range []string{"inputs.apiKey", "inputs.tabbed", "inputs.multiline"} {
			if strings.Contains(result, unwanted) {
				t.Fatalf("still contains %q", unwanted)
			}
		}
	})

	t.Run("nested input keys", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  config: ${{ inputs.database.host }}
  port: ${{ inputs.database.port }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, want := range []string{"${{ secrets.database.host }}", "${{ secrets.database.port }}"} {
			if !strings.Contains(result, want) {
				t.Fatalf("missing %q", want)
			}
		}
		if strings.Contains(result, "inputs.database") {
			t.Fatalf("unreplaced inputs")
		}
	})

	t.Run("multiple inputs on same line", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  connectionString: "host=${{ inputs.host }};port=${{ inputs.port }};user=${{ inputs.user }}"
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, name := range []string{"host", "port", "user"} {
			if !strings.Contains(result, "${{ secrets."+name+" }}") || strings.Contains(result, "inputs."+name) {
				t.Fatalf("bad replacement for %s: %s", name, result)
			}
		}
	})

	t.Run("preserves malformed template variables", func(t *testing.T) {
		yamlContent := `
name: Test
version: 1.0.0
data:
  value1: ${{ inputs.valid }}
  value2: ${{ malformed.inputs.something }}
  value3: ${{ input.typo }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, want := range []string{"${{ secrets.valid }}", "${{ malformed.inputs.something }}", "${{ input.typo }}"} {
			if !strings.Contains(result, want) {
				t.Fatalf("missing %q in %s", want, result)
			}
		}
		if strings.Contains(result, "inputs.valid") {
			t.Fatalf("valid input not replaced")
		}
	})

	t.Run("complex YAML structure", func(t *testing.T) {
		yamlContent := `
name: Complex Test
version: 1.0.0
models:
  - name: gpt-4
    apiKey: ${{ inputs.openaiKey }}
prompts:
  - name: system
    content: "You are a helpful assistant. API key: ${{ inputs.openaiKey }}"
rules:
  - "Use ${{ inputs.style }} formatting"
data:
  config:
    database:
      host: ${{ inputs.dbHost }}
      password: ${{ inputs.dbPassword }}
    external:
      secret: ${{ secrets.external }}
      other: ${{ other.variable }}
`
		result := ReplaceInputsWithSecrets(yamlContent)
		for _, want := range []string{"${{ secrets.openaiKey }}", "${{ secrets.style }}", "${{ secrets.dbHost }}", "${{ secrets.dbPassword }}", "${{ secrets.external }}", "${{ other.variable }}"} {
			if !strings.Contains(result, want) {
				t.Fatalf("missing %q", want)
			}
		}
		for _, unwanted := range []string{"inputs.openaiKey", "inputs.style", "inputs.dbHost", "inputs.dbPassword"} {
			if strings.Contains(result, unwanted) {
				t.Fatalf("still contains %q", unwanted)
			}
		}
	})
}

func TestGetTemplateVariablesEdgeCases(t *testing.T) {
	if result := GetTemplateVariables(""); len(result) != 0 {
		t.Fatalf("result = %v", result)
	}
	if result := GetTemplateVariables("${{ secrets.apiKey }}"); !reflect.DeepEqual(result, []string{"secrets.apiKey"}) {
		t.Fatalf("result = %v", result)
	}
	result := GetTemplateVariables("${{ secrets.key1 }} and ${{ inputs.key2 }}")
	if len(result) != 2 {
		t.Fatalf("result = %v", result)
	}
	contains := func(list []string, target string) bool {
		for _, item := range list {
			if item == target {
				return true
			}
		}
		return false
	}
	if !contains(result, "secrets.key1") || !contains(result, "inputs.key2") {
		t.Fatalf("result = %v", result)
	}
}

func TestFillTemplateVariablesEdgeCases(t *testing.T) {
	if result := FillTemplateVariables("", map[string]string{}); result != "" {
		t.Fatalf("result = %q", result)
	}
	result := FillTemplateVariables("${{ secrets.apiKey }}", map[string]string{"secrets.apiKey": "my-secret-key"})
	if result != "my-secret-key" {
		t.Fatalf("result = %q", result)
	}
	result = FillTemplateVariables("${{ secrets.apiKey }}", map[string]string{})
	if result != "${{ secrets.apiKey }}" {
		t.Fatalf("result = %q", result)
	}
}

// captureStderr 执行 fn 并返回期间写到 stderr 的内容。
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = original }()
	fn()
	w.Close()
	data, _ := io.ReadAll(r)
	return string(data)
}

func TestParseAssistantUnrolledErrorRedaction(t *testing.T) {
	t.Run("does not log rendered secrets when YAML parsing fails", func(t *testing.T) {
		secret := "[redacted]"
		configYaml := `name: Test Agent
version: 1.0.0
models:
  - name: model
    model: modelname
    provider: openai
    apiKey: "` + secret + `
`
		var parseErr error
		output := captureStderr(t, func() {
			_, parseErr = ParseAssistantUnrolled(configYaml)
		})
		if parseErr == nil {
			t.Fatal("expected error")
		}
		if !strings.Contains(output, "Failed to parse unrolled assistant") {
			t.Fatalf("output = %q", output)
		}
		if strings.Contains(output, secret) || strings.Contains(output, configYaml) || strings.Contains(output, "apiKey") {
			t.Fatalf("leaked content: %q", output)
		}
	})

	t.Run("does not log secret values echoed by enum validation errors", func(t *testing.T) {
		// 使用不含 YAML 保留字符的占位密钥：TS 原用例的 "[redacted]" 会被 YAML 解析成数组，
		// 在只看首个校验错误的 Go 实现里会先报 apiKey 类型错误，掩盖 roles 枚举错误。
		apiKey := "sk-test-secret"
		enumSecret := "secret-enum-value"
		configYaml := `name: Test Agent
version: 1.0.0
models:
  - name: model
    model: modelname
    provider: openai
    apiKey: ` + apiKey + `
    roles:
      - ` + enumSecret + `
`
		var parseErr error
		output := captureStderr(t, func() {
			_, parseErr = ParseAssistantUnrolled(configYaml)
		})
		if parseErr == nil {
			t.Fatal("expected error")
		}
		if !strings.Contains(output, "Failed to parse unrolled assistant") {
			t.Fatalf("output = %q", output)
		}
		if !strings.Contains(output, "models.0.roles.0") {
			t.Fatalf("output missing path: %q", output)
		}
		for _, forbidden := range []string{apiKey, enumSecret, configYaml} {
			if strings.Contains(output, forbidden) {
				t.Fatalf("output leaked %q: %q", forbidden, output)
			}
		}
		if strings.Contains(parseErr.Error(), apiKey) || strings.Contains(parseErr.Error(), enumSecret) {
			t.Fatalf("error leaked secret: %v", parseErr)
		}
	})
}
