// 工作区块文件内容模板与文件名分配测试。
//
// 来源：core/config/workspace/workspaceBlocks.vitest.ts
package workspace

import (
	"fmt"
	"strings"
	"testing"
)

func TestGetFileContentRules(t *testing.T) {
	result := GetFileContent(BlockTypeRules)
	if !strings.Contains(result, "Your rule content") {
		t.Fatalf("missing rule content: %s", result)
	}
	if !strings.Contains(result, "A description of your rule") {
		t.Fatalf("missing description: %s", result)
	}
}

func TestGetFileContentModels(t *testing.T) {
	result := GetFileContent(BlockTypeModels)
	for _, want := range []string{"name: New model", "version: 0.0.1", "schema: v1", "models:", "provider: anthropic"} {
		if !strings.Contains(result, want) {
			t.Fatalf("missing %q in:\n%s", want, result)
		}
	}
}

func TestGetFileContentDifferentBlockTypes(t *testing.T) {
	contextResult := GetFileContent(BlockTypeContext)
	for _, want := range []string{"name: New context", "context:", "provider: file"} {
		if !strings.Contains(contextResult, want) {
			t.Fatalf("context missing %q: %s", want, contextResult)
		}
	}

	docsResult := GetFileContent(BlockTypeDocs)
	for _, want := range []string{"name: New doc", "docs:", "startUrl: https://github.com/linanwanttodo/TNT/tree/main/docs"} {
		if !strings.Contains(docsResult, want) {
			t.Fatalf("docs missing %q: %s", want, docsResult)
		}
	}

	promptsResult := GetFileContent(BlockTypePrompts)
	for _, want := range []string{"name: New prompt", "description: New prompt", "invokable: true", "thorough suite of unit tests", "---"} {
		if !strings.Contains(promptsResult, want) {
			t.Fatalf("prompts missing %q: %s", want, promptsResult)
		}
	}

	mcpResult := GetFileContent(BlockTypeMcpServers)
	if !strings.Contains(mcpResult, "name: New MCP server") {
		t.Fatalf("mcp missing name: %s", mcpResult)
	}
	parsed := parseConfigYamlBlock(mcpResult)
	if _, ok := getBlockType(parsed); ok {
		t.Fatalf("mcp placeholder must not define an active block")
	}
	if servers, _ := parsed["mcpServers"].([]any); len(servers) != 0 {
		t.Fatalf("mcp placeholder must have no active servers")
	}
}

func TestFindAvailableFilenameBase(t *testing.T) {
	none := func(uri string) (bool, error) { return false, nil }
	result, err := FindAvailableFilename("/workspace/.tnt/models", BlockTypeModels, none, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/workspace/.tnt/models/new-model.yaml" {
		t.Fatalf("got %q", result)
	}
}

func TestFindAvailableFilenameCounter(t *testing.T) {
	exists := func(uri string) (bool, error) {
		return uri == "/workspace/.tnt/models/new-model.yaml", nil
	}
	result, err := FindAvailableFilename("/workspace/.tnt/models", BlockTypeModels, exists, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/workspace/.tnt/models/new-model-1.yaml" {
		t.Fatalf("got %q", result)
	}
}

func TestFindAvailableFilenameIncrementsUntilFree(t *testing.T) {
	existing := map[string]bool{
		"/workspace/.tnt/context/new-context.yaml":   true,
		"/workspace/.tnt/context/new-context-1.yaml": true,
		"/workspace/.tnt/context/new-context-2.yaml": true,
	}
	exists := func(uri string) (bool, error) { return existing[uri], nil }
	result, err := FindAvailableFilename("/workspace/.tnt/context", BlockTypeContext, exists, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/workspace/.tnt/context/new-context-3.yaml" {
		t.Fatalf("got %q", result)
	}
}

func TestFindAvailableFilenameExtensionsByBlockType(t *testing.T) {
	none := func(uri string) (bool, error) { return false, nil }
	cases := []struct {
		blockType BlockType
		expected  string
	}{
		{BlockTypeModels, "/test/new-model.yaml"},
		{BlockTypeContext, "/test/new-context.yaml"},
		{BlockTypeRules, "/test/new-rule.md"},
		{BlockTypeDocs, "/test/new-doc.yaml"},
		{BlockTypePrompts, "/test/new-prompt.md"},
		{BlockTypeMcpServers, "/test/new-mcp-server.yaml"},
	}
	for _, tc := range cases {
		result, err := FindAvailableFilename("/test", tc.blockType, none, "", false, "")
		if err != nil {
			t.Fatal(err)
		}
		if result != tc.expected {
			t.Fatalf("blockType %s: got %q want %q", tc.blockType, result, tc.expected)
		}
	}
}

func TestFindAvailableFilenameCustomExtension(t *testing.T) {
	none := func(uri string) (bool, error) { return false, nil }
	result, err := FindAvailableFilename("/test", BlockTypeModels, none, "json", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/test/new-model.json" {
		t.Fatalf("got %q", result)
	}
}

func TestFindAvailableFilenameRulesMarkdownCounter(t *testing.T) {
	existing := map[string]bool{
		"/workspace/.tnt/rules/new-rule.md":   true,
		"/workspace/.tnt/rules/new-rule-1.md": true,
	}
	exists := func(uri string) (bool, error) { return existing[uri], nil }
	result, err := FindAvailableFilename("/workspace/.tnt/rules", BlockTypeRules, exists, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/workspace/.tnt/rules/new-rule-2.md" {
		t.Fatalf("got %q", result)
	}
}

func TestFindAvailableFilenameLargeCounter(t *testing.T) {
	existing := map[string]bool{"/workspace/.tnt/prompts/new-prompt.md": true}
	for i := 1; i < 100; i++ {
		existing[fmt.Sprintf("/workspace/.tnt/prompts/new-prompt-%d.md", i)] = true
	}
	exists := func(uri string) (bool, error) { return existing[uri], nil }
	result, err := FindAvailableFilename("/workspace/.tnt/prompts", BlockTypePrompts, exists, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result != "/workspace/.tnt/prompts/new-prompt-100.md" {
		t.Fatalf("got %q", result)
	}
}
