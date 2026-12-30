// 来源：packages/config-yaml/src/__tests__/index.vitest.ts
package tests

import (
	"os"
	"strings"
	"testing"

	config_yaml "github.com/linanwanttodo/TNT/internal/packages/config_yaml"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/load"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

var (
	userSecrets = map[string]string{
		"OPENAI_API_KEY": "sk-123",
	}
	orgSecrets = map[string]string{
		"GEMINI_API_KEY": "gemini-api-key",
	}
	proxyEnvSecrets = map[string]string{
		"ANTHROPIC_API_KEY": "sk-ant-env",
		"GEMINI_API_KEY":    "gemini-api-key-env",
	}
)

type mapSecretStore struct {
	values map[string]string
}

func (s mapSecretStore) Get(secretName string) (*string, error) {
	if value, ok := s.values[secretName]; ok {
		return &value, nil
	}
	return nil, nil
}

func (s mapSecretStore) Set(secretName string, secretValue string) error {
	return nil
}

type testPlatformSecretStore struct{}

func (testPlatformSecretStore) GetSecretFromSecretLocation(location interfaces.SecretLocation) (*string, error) {
	value := ""
	switch location.SecretType {
	case interfaces.SecretTypePackage:
		return nil, nil
	case interfaces.SecretTypeUser:
		v, ok := userSecrets[location.SecretName]
		if !ok {
			return nil, nil
		}
		value = v
	case interfaces.SecretTypeOrganization:
		v, ok := orgSecrets[location.SecretName]
		if !ok {
			return nil, nil
		}
		value = v
	case interfaces.SecretTypeModelsAddOn:
		if location.BlockSlug != nil &&
			location.BlockSlug.OwnerSlug == "test-org" &&
			location.BlockSlug.PackageSlug == "claude35sonnet" &&
			location.SecretName == "ANTHROPIC_API_KEY" {
			return strPtr("sk-ant"), nil
		}
		return nil, nil
	default:
		return nil, nil
	}
	return &value, nil
}

type testPlatformClient struct{}

func (testPlatformClient) ResolveFQSNs(fqsns []interfaces.FQSN) ([]*interfaces.SecretResult, error) {
	orgScope := "test-org"
	results := make([]*interfaces.SecretResult, 0, len(fqsns))
	for _, fqsn := range fqsns {
		result, err := interfaces.ResolveFQSN("test-user", fqsn, testPlatformSecretStore{}, &orgScope)
		if err != nil {
			return nil, err
		}
		results = append(results, &result)
	}
	return results, nil
}

type fileRegistry struct{}

func (fileRegistry) GetContent(id interfaces.PackageIdentifier) (string, error) {
	path := ""
	if id.URIType == interfaces.URITypeSlug {
		slug := id.FullSlug.OwnerSlug + "/" + id.FullSlug.PackageSlug
		path = "testdata/packages/" + slug + ".yaml"
	} else {
		path = strings.Replace(id.FileURI, "./src/__tests__/", "testdata/", 1)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func strPtr(s string) *string { return &s }

func unrollE2E(t *testing.T, id interfaces.PackageIdentifier, options load.UnrollAssistantOptions) *schemas.AssistantUnrolled {
	t.Helper()
	if options.PlatformClient == nil {
		options.PlatformClient = testPlatformClient{}
	}
	if options.CurrentUserSlug == "" {
		options.CurrentUserSlug = "test-user"
	}
	options.RenderSecrets = true
	result, err := load.UnrollAssistant(id, fileRegistry{}, options)
	if err != nil {
		t.Fatalf("unrollAssistant error: %v", err)
	}
	if result.Config == nil {
		t.Fatalf("config is nil, errors=%v", result.Errors)
	}
	return result.Config
}

func TestE2EUnrollAssistant(t *testing.T) {
	agentID := interfaces.SlugPackageIdentifier("test-org", "agent", "latest")

	t.Run("single block that does not exist", func(t *testing.T) {
		id := interfaces.SlugPackageIdentifier("test-org", "agent-with-non-existing-block", "latest")
		config := unrollE2E(t, id, load.UnrollAssistantOptions{})
		rules, _ := (*config)["rules"].([]any)
		if len(rules) == 0 || rules[0] != nil {
			t.Fatalf("rules = %#v", rules)
		}
	})

	t.Run("correctly unrolls assistant", func(t *testing.T) {
		config := unrollE2E(t, agentID, load.UnrollAssistantOptions{})
		models, _ := (*config)["models"].([]any)
		if len(models) != 4 {
			t.Fatalf("models len = %d: %#v", len(models), models)
		}
		if models[0].(map[string]any)["apiKey"] != "sk-123" {
			t.Fatalf("openai apiKey = %v", models[0].(map[string]any)["apiKey"])
		}
		if models[1].(map[string]any)["provider"] != "gemini" {
			t.Fatalf("gemini provider = %v", models[1].(map[string]any)["provider"])
		}
		if models[2].(map[string]any)["provider"] != "anthropic" {
			t.Fatalf("anthropic provider = %v", models[2].(map[string]any)["provider"])
		}
		proxyOllama := models[3].(map[string]any)
		if proxyOllama["provider"] != "ollama" {
			t.Fatalf("proxyOllama provider = %v", proxyOllama["provider"])
		}
		completionOptions := proxyOllama["defaultCompletionOptions"].(map[string]any)
		if completionOptions["stream"] != false {
			t.Fatalf("stream = %v", completionOptions["stream"])
		}

		rules, _ := (*config)["rules"].([]any)
		if len(rules) != 2 {
			t.Fatalf("rules len = %d", len(rules))
		}
		docs, _ := (*config)["docs"].([]any)
		if len(docs) == 0 {
			t.Fatal("docs empty")
		}
		doc := docs[0].(map[string]any)
		if doc["startUrl"] != "https://docs.python.org/release/3.13.1" ||
			doc["rootUrl"] != "https://docs.python.org/release/3.13.1" {
			t.Fatalf("doc = %#v", doc)
		}
	})

	t.Run("unrolls assistant with injected blocks", func(t *testing.T) {
		config := unrollE2E(t, agentID, load.UnrollAssistantOptions{
			InjectBlocks: []interfaces.PackageIdentifier{
				interfaces.SlugPackageIdentifier("test-org", "rules", "latest"),
				interfaces.FilePackageIdentifier("./src/__tests__/local-files/rules.yaml"),
			},
		})
		rules, _ := (*config)["rules"].([]any)
		if len(rules) != 3 {
			t.Fatalf("rules len = %d", len(rules))
		}
		docs, _ := (*config)["docs"].([]any)
		if docs[0].(map[string]any)["startUrl"] != "https://docs.python.org/release/3.13.1" {
			t.Fatalf("doc = %#v", docs[0])
		}
		injectedRule, ok := rules[2].(map[string]any)
		if !ok || injectedRule["rule"] != "Be humble" {
			t.Fatalf("injected rule = %#v", rules[2])
		}
	})

	t.Run("duplicate detection happens in assistant first then injected blocks", func(t *testing.T) {
		config := unrollE2E(t, interfaces.FilePackageIdentifier("./src/__tests__/local-files/duplicate-test-agent.yaml"), load.UnrollAssistantOptions{
			InjectBlocks: []interfaces.PackageIdentifier{
				interfaces.FilePackageIdentifier("./src/__tests__/local-files/rules.yaml"),
				interfaces.FilePackageIdentifier("./src/__tests__/local-files/mcpServer.yaml"),
				interfaces.FilePackageIdentifier("./src/__tests__/local-files/prompt.yaml"),
			},
		})
		checks := []struct {
			key  string
			want int
		}{
			{"models", 1}, {"context", 1}, {"mcpServers", 1}, {"rules", 1}, {"prompts", 1}, {"docs", 1},
		}
		for _, check := range checks {
			list, _ := (*config)[check.key].([]any)
			if len(list) != check.want {
				t.Errorf("%s len = %d, want %d", check.key, len(list), check.want)
			}
		}
	})

	t.Run("errors when a block is blocklisted", func(t *testing.T) {
		result, err := load.UnrollAssistant(agentID, fileRegistry{}, load.UnrollAssistantOptions{
			RenderSecrets:     true,
			PlatformClient:    testPlatformClient{},
			CurrentUserSlug:   "test-user",
			BlocklistedBlocks: []interfaces.PackageSlug{{OwnerSlug: "test-org", PackageSlug: "gemini"}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !hasErrorContaining(result.Errors, "test-org/gemini is block listed and can not be used.") {
			t.Fatalf("errors = %#v", result.Errors)
		}
	})

	t.Run("errors when a block is not on the allowlist", func(t *testing.T) {
		result, err := load.UnrollAssistant(agentID, fileRegistry{}, load.UnrollAssistantOptions{
			RenderSecrets:   true,
			PlatformClient:  testPlatformClient{},
			CurrentUserSlug: "test-user",
			AllowlistedBlocks: []interfaces.PackageSlug{
				{OwnerSlug: "test-org", PackageSlug: "docs"},
				{OwnerSlug: "test-org", PackageSlug: "rules"},
				{OwnerSlug: "test-org", PackageSlug: "claude35sonnet"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !hasErrorContaining(result.Errors, "test-org/gemini is block listed and can not be used.") {
			t.Fatalf("errors = %#v", result.Errors)
		}
	})

	t.Run("allows blocks on the allowlist", func(t *testing.T) {
		config := unrollE2E(t, agentID, load.UnrollAssistantOptions{
			AllowlistedBlocks: []interfaces.PackageSlug{
				{OwnerSlug: "test-org", PackageSlug: "docs"},
				{OwnerSlug: "test-org", PackageSlug: "rules"},
				{OwnerSlug: "test-org", PackageSlug: "gemini"},
				{OwnerSlug: "test-org", PackageSlug: "claude35sonnet"},
			},
		})
		models, _ := (*config)["models"].([]any)
		rules, _ := (*config)["rules"].([]any)
		docs, _ := (*config)["docs"].([]any)
		if len(models) != 4 || len(rules) != 2 || len(docs) != 1 {
			t.Fatalf("models=%d rules=%d docs=%d", len(models), len(rules), len(docs))
		}
	})

	t.Run("does not affect file-based blocks with allow/blocklists", func(t *testing.T) {
		config := unrollE2E(t, interfaces.FilePackageIdentifier("./src/__tests__/local-files/duplicate-test-agent.yaml"), load.UnrollAssistantOptions{
			BlocklistedBlocks: []interfaces.PackageSlug{{OwnerSlug: "test-org", PackageSlug: "docs"}},
			InjectBlocks: []interfaces.PackageIdentifier{
				interfaces.FilePackageIdentifier("./src/__tests__/local-files/rules.yaml"),
			},
		})
		models, _ := (*config)["models"].([]any)
		context, _ := (*config)["context"].([]any)
		rules, _ := (*config)["rules"].([]any)
		if len(models) != 1 || len(context) != 1 || len(rules) <= 0 {
			t.Fatalf("models=%d context=%d rules=%d", len(models), len(context), len(rules))
		}
	})
}

func hasErrorContaining(errs []config_yaml.ConfigValidationError, want string) bool {
	for _, err := range errs {
		if strings.Contains(err.Message, want) {
			return true
		}
	}
	return false
}
