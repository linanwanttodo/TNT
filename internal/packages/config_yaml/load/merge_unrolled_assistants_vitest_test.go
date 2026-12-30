// 来源：packages/config-yaml/src/load/mergeUnrolledAssistants.vitest.ts
package load

import (
	"os"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func testBaseAPIKey() string {
	if v := os.Getenv("TNT_TEST_BASE_API_KEY"); v != "" {
		return v
	}
	return "base-test-key"
}

func testIncomingAPIKey() string {
	if v := os.Getenv("TNT_TEST_INCOMING_API_KEY"); v != "" {
		return v
	}
	return "incoming-test-key"
}

func createBaseAssistant() schemas.AssistantUnrolled {
	return schemas.AssistantUnrolled{
		"name":    "Base Assistant",
		"version": "1.0.0",
		"models": []any{
			map[string]any{"name": "gpt-4", "model": "gpt-4", "provider": "openai"},
		},
		"context": []any{map[string]any{"provider": "file"}},
		"rules": []any{
			map[string]any{"name": "typescript-style", "rule": "Use TypeScript best practices"},
		},
		"prompts": []any{
			map[string]any{"name": "code-review", "description": "Review code for best practices", "prompt": "Please review this code"},
		},
		"docs": []any{
			map[string]any{"name": "api-docs", "startUrl": "https://api.example.com/docs"},
		},
		"data": []any{
			map[string]any{"name": "user-data", "destination": "memory", "schema": "0.1.0"},
		},
		"mcpServers": []any{
			map[string]any{"name": "filesystem", "command": "npx", "args": []any{"@modelcontextprotocol/server-filesystem"}, "env": map[string]any{"ROOT_PATH": "/tmp"}},
		},
		"env": map[string]any{"API_KEY": testBaseAPIKey()},
		"requestOptions": map[string]any{
			"timeout": float64(5000),
			"headers": map[string]any{"X-Base": "value"},
		},
	}
}

func createIncomingAssistant() schemas.AssistantUnrolled {
	return schemas.AssistantUnrolled{
		"name":    "Incoming Assistant",
		"version": "1.1.0",
		"models": []any{
			map[string]any{"name": "gpt-3.5-turbo", "model": "gpt-3.5-turbo", "provider": "openai"},
		},
		"context": []any{map[string]any{"provider": "git"}},
		"rules": []any{
			map[string]any{"name": "code-formatting", "rule": "Use Prettier for code formatting"},
		},
		"prompts": []any{
			map[string]any{"name": "bug-fix", "description": "Fix bugs in code", "prompt": "Please fix the bug in this code"},
		},
		"docs": []any{
			map[string]any{"name": "user-guide", "startUrl": "https://docs.example.com/guide"},
		},
		"data": []any{
			map[string]any{"name": "project-data", "destination": "filesystem", "schema": "0.1.0"},
		},
		"mcpServers": []any{
			map[string]any{"name": "git-server", "command": "npx", "args": []any{"@modelcontextprotocol/server-git"}},
		},
		"env": map[string]any{"API_TOKEN": "incoming-token", "API_KEY": testIncomingAPIKey()},
		"requestOptions": map[string]any{
			"timeout": float64(3000),
			"headers": map[string]any{"X-Incoming": "value", "X-Base": "overridden"},
		},
	}
}

func namesOf(list []any) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			name, _ := m["name"].(string)
			out = append(out, name)
		} else if s, ok := item.(string); ok {
			out = append(out, s)
		} else {
			out = append(out, "")
		}
	}
	return out
}

func TestMergeUnrolledAssistants(t *testing.T) {
	t.Run("merges all block types without duplicates", func(t *testing.T) {
		result := MergeUnrolledAssistants(createBaseAssistant(), createIncomingAssistant())

		if got := namesOf(result["models"].([]any)); !reflect.DeepEqual(got, []string{"gpt-3.5-turbo", "gpt-4"}) {
			t.Fatalf("models = %v", got)
		}
		providers := []string{}
		for _, item := range result["context"].([]any) {
			providers = append(providers, item.(map[string]any)["provider"].(string))
		}
		if !reflect.DeepEqual(providers, []string{"git", "file"}) {
			t.Fatalf("context providers = %v", providers)
		}
		if got := namesOf(result["rules"].([]any)); !reflect.DeepEqual(got, []string{"code-formatting", "typescript-style"}) {
			t.Fatalf("rules = %v", got)
		}
		if got := namesOf(result["prompts"].([]any)); !reflect.DeepEqual(got, []string{"bug-fix", "code-review"}) {
			t.Fatalf("prompts = %v", got)
		}
		if got := namesOf(result["docs"].([]any)); !reflect.DeepEqual(got, []string{"user-guide", "api-docs"}) {
			t.Fatalf("docs = %v", got)
		}
		if got := namesOf(result["data"].([]any)); !reflect.DeepEqual(got, []string{"project-data", "user-data"}) {
			t.Fatalf("data = %v", got)
		}
		if got := namesOf(result["mcpServers"].([]any)); !reflect.DeepEqual(got, []string{"git-server", "filesystem"}) {
			t.Fatalf("mcpServers = %v", got)
		}
	})

	t.Run("deduplicates models by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name":    "Incoming Assistant",
			"version": "1.1.0",
			"models": []any{
				map[string]any{"name": "gpt-4", "model": "gpt-4", "provider": "openai"},
				map[string]any{"name": "claude-3", "model": "claude-3-sonnet-20240229", "provider": "anthropic"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		models := result["models"].([]any)
		if len(models) != 2 || !reflect.DeepEqual(namesOf(models), []string{"gpt-4", "claude-3"}) {
			t.Fatalf("models = %v", namesOf(models))
		}
		if models[0].(map[string]any)["model"] != "gpt-4" {
			t.Fatalf("model = %#v", models[0])
		}
	})

	t.Run("deduplicates context by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name":    "Incoming Assistant",
			"version": "1.1.0",
			"context": []any{
				map[string]any{"name": "file-context", "provider": "file"},
				map[string]any{"name": "terminal", "provider": "terminal"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		context := result["context"].([]any)
		providers := []string{}
		for _, item := range context {
			providers = append(providers, item.(map[string]any)["provider"].(string))
		}
		if len(context) != 3 || !reflect.DeepEqual(providers, []string{"file", "terminal", "file"}) {
			t.Fatalf("context = %v", providers)
		}
	})

	t.Run("keeps multiple context providers with different params.title", func(t *testing.T) {
		base := schemas.AssistantUnrolled{"name": "Base Assistant", "version": "1.0.0"}
		incoming := schemas.AssistantUnrolled{
			"name":    "Incoming Assistant",
			"version": "1.1.0",
			"context": []any{
				map[string]any{"provider": "http", "params": map[string]any{"url": "http://localhost:5000/context", "title": "http-provider-5000", "displayTitle": "HTTP Provider 5000"}},
				map[string]any{"provider": "http", "params": map[string]any{"url": "http://localhost:5001/context", "title": "http-provider-5001", "displayTitle": "HTTP Provider 5001"}},
				map[string]any{"provider": "http", "params": map[string]any{"url": "http://localhost:5002/context", "title": "http-provider-5002", "displayTitle": "HTTP Provider 5002"}},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		context := result["context"].([]any)
		if len(context) != 3 {
			t.Fatalf("context len = %d", len(context))
		}
		titles := []string{}
		for _, item := range context {
			titles = append(titles, item.(map[string]any)["params"].(map[string]any)["title"].(string))
		}
		if !reflect.DeepEqual(titles, []string{"http-provider-5000", "http-provider-5001", "http-provider-5002"}) {
			t.Fatalf("titles = %v", titles)
		}
	})

	t.Run("deduplicates rules by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name":    "Incoming Assistant",
			"version": "1.1.0",
			"rules": []any{
				map[string]any{"name": "typescript-style", "rule": "Use different TypeScript practices"},
				map[string]any{"name": "naming-convention", "rule": "Use camelCase for variables"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		rules := result["rules"].([]any)
		if len(rules) != 2 || !reflect.DeepEqual(namesOf(rules), []string{"typescript-style", "naming-convention"}) {
			t.Fatalf("rules = %v", namesOf(rules))
		}
		if rules[0].(map[string]any)["rule"] != "Use different TypeScript practices" {
			t.Fatalf("rule[0] = %#v", rules[0])
		}
	})

	t.Run("deduplicates string rules", func(t *testing.T) {
		base := schemas.AssistantUnrolled{
			"name": "Base Assistant", "version": "1.0.0",
			"rules": []any{"Use semicolons", "Format with Prettier"},
		}
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"rules": []any{"Use semicolons", "Use const instead of let"},
		}
		result := MergeUnrolledAssistants(base, incoming)
		if !reflect.DeepEqual(result["rules"], []any{"Use semicolons", "Use const instead of let", "Format with Prettier"}) {
			t.Fatalf("rules = %#v", result["rules"])
		}
	})

	t.Run("deduplicates prompts by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"prompts": []any{
				map[string]any{"name": "code-review", "description": "Different review process", "prompt": "Different review prompt"},
				map[string]any{"name": "documentation", "description": "Generate documentation", "prompt": "Create docs for this code"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		prompts := result["prompts"].([]any)
		if len(prompts) != 2 || !reflect.DeepEqual(namesOf(prompts), []string{"code-review", "documentation"}) {
			t.Fatalf("prompts = %v", namesOf(prompts))
		}
		if prompts[0].(map[string]any)["description"] != "Different review process" {
			t.Fatalf("prompt[0] = %#v", prompts[0])
		}
	})

	t.Run("deduplicates docs by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"docs": []any{
				map[string]any{"name": "api-docs", "startUrl": "https://different-api.example.com/docs"},
				map[string]any{"name": "tutorials", "startUrl": "https://tutorials.example.com"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		docs := result["docs"].([]any)
		if len(docs) != 2 || !reflect.DeepEqual(namesOf(docs), []string{"api-docs", "tutorials"}) {
			t.Fatalf("docs = %v", namesOf(docs))
		}
		if docs[0].(map[string]any)["startUrl"] != "https://different-api.example.com/docs" {
			t.Fatalf("docs[0] = %#v", docs[0])
		}
	})

	t.Run("deduplicates data by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"data": []any{
				map[string]any{"name": "user-data", "destination": "different-provider", "schema": "0.1.0"},
				map[string]any{"name": "system-data", "destination": "system", "schema": "0.1.0"},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		data := result["data"].([]any)
		if len(data) != 2 || !reflect.DeepEqual(namesOf(data), []string{"user-data", "system-data"}) {
			t.Fatalf("data = %v", namesOf(data))
		}
		if data[0].(map[string]any)["destination"] != "different-provider" {
			t.Fatalf("data[0] = %#v", data[0])
		}
	})

	t.Run("deduplicates mcpServers by name", func(t *testing.T) {
		base := createBaseAssistant()
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"mcpServers": []any{
				map[string]any{"name": "filesystem", "command": "different-command", "args": []any{"different-args"}},
				map[string]any{"name": "database", "command": "db-server", "args": []any{"--port", "5432"}},
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		servers := result["mcpServers"].([]any)
		if len(servers) != 2 || !reflect.DeepEqual(namesOf(servers), []string{"filesystem", "database"}) {
			t.Fatalf("mcpServers = %v", namesOf(servers))
		}
		if servers[0].(map[string]any)["command"] != "different-command" {
			t.Fatalf("server[0] = %#v", servers[0])
		}
	})

	t.Run("handles null values in arrays", func(t *testing.T) {
		base := schemas.AssistantUnrolled{
			"name": "Base Assistant", "version": "1.0.0",
			"models": []any{
				nil,
				map[string]any{"name": "gpt-4", "model": "gpt-4", "provider": "openai"},
			},
		}
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"models": []any{
				map[string]any{"name": "claude-3", "model": "claude-3-sonnet-20240229", "provider": "anthropic"},
				nil,
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		models := result["models"].([]any)
		if len(models) != 2 || !reflect.DeepEqual(namesOf(models), []string{"claude-3", "gpt-4"}) {
			t.Fatalf("models = %v", namesOf(models))
		}
	})

	t.Run("merges env with incoming overriding base", func(t *testing.T) {
		result := MergeUnrolledAssistants(createBaseAssistant(), createIncomingAssistant())
		want := map[string]any{"API_KEY": testIncomingAPIKey(), "API_TOKEN": "incoming-token"}
		if !reflect.DeepEqual(result["env"], want) {
			t.Fatalf("env = %#v", result["env"])
		}
	})

	t.Run("merges requestOptions correctly", func(t *testing.T) {
		result := MergeUnrolledAssistants(createBaseAssistant(), createIncomingAssistant())
		want := map[string]any{
			"timeout": float64(5000),
			"headers": map[string]any{"X-Base": "value", "X-Incoming": "value"},
		}
		if !reflect.DeepEqual(result["requestOptions"], want) {
			t.Fatalf("requestOptions = %#v", result["requestOptions"])
		}
	})

	t.Run("handles empty arrays and undefined fields", func(t *testing.T) {
		base := schemas.AssistantUnrolled{"name": "Base Assistant", "version": "1.0.0", "models": []any{}}
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"models": []any{map[string]any{"name": "gpt-4", "model": "gpt-4", "provider": "openai"}},
			"rules":  []any{},
		}
		result := MergeUnrolledAssistants(base, incoming)
		models := result["models"].([]any)
		if len(models) != 1 || models[0].(map[string]any)["name"] != "gpt-4" {
			t.Fatalf("models = %#v", models)
		}
		if _, exists := result["context"]; exists {
			t.Fatalf("context should be absent")
		}
		if _, exists := result["rules"]; exists {
			t.Fatalf("rules should be absent")
		}
	})

	t.Run("preserves name and version from base", func(t *testing.T) {
		result := MergeUnrolledAssistants(createBaseAssistant(), createIncomingAssistant())
		if result["name"] != "Base Assistant" || result["version"] != "1.0.0" {
			t.Fatalf("name=%v version=%v", result["name"], result["version"])
		}
	})

	t.Run("complex mixed deduplication", func(t *testing.T) {
		base := schemas.AssistantUnrolled{
			"name": "Base Assistant", "version": "1.0.0",
			"rules": []any{
				"Simple rule 1",
				map[string]any{"name": "complex-rule", "rule": "Complex rule description"},
				"Simple rule 2",
			},
		}
		incoming := schemas.AssistantUnrolled{
			"name": "Incoming Assistant", "version": "1.1.0",
			"rules": []any{
				"Simple rule 1",
				map[string]any{"name": "complex-rule", "rule": "Different complex rule description"},
				map[string]any{"name": "new-complex-rule", "rule": "New complex rule"},
				"Simple rule 3",
			},
		}
		result := MergeUnrolledAssistants(base, incoming)
		want := []any{
			"Simple rule 1",
			map[string]any{"name": "complex-rule", "rule": "Different complex rule description"},
			map[string]any{"name": "new-complex-rule", "rule": "New complex rule"},
			"Simple rule 3",
			"Simple rule 2",
		}
		if !reflect.DeepEqual(result["rules"], want) {
			t.Fatalf("rules = %#v", result["rules"])
		}
	})
}
