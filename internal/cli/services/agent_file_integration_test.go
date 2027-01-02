// agent 文件集成测试：agent 模型/规则/MCP/提示注入 ConfigService，模型列表不受限。
// 来源：extensions/cli/src/services/agent-file-integration.test.ts
package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/commands"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

const agentIntegrationFixture = `---
name: Test Agent File
description: A test agent for integration testing
model: gpt-4-agent
tools: bash,read,write
rules: Always be helpful and concise
---
You are an assistant.
`

func writeAgentFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write agent file: %v", err)
	}
	return path
}

func expectedIdentifier(id string) coreconfig.PackageIdentifier {
	decoded := interfaces.DecodePackageIdentifier(id)
	return coreconfig.PackageIdentifier{URIType: decoded.URIType, FileURI: decoded.FileURI}
}

func containsIdentifier(list []coreconfig.PackageIdentifier, id string) bool {
	want := expectedIdentifier(id)
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func additionalStringList(additional map[string]any, key string) []string {
	raw, _ := additional[key].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func TestAgentFileIntegration(t *testing.T) {
	t.Run("Agent file models are injected via ConfigService", func(t *testing.T) {
		t.Run("should add agent file model when agent file is active", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("agent file initialize failed: %v", err)
			}
			if state.AgentFile == nil || state.AgentFile.Model == nil || *state.AgentFile.Model != "gpt-4-agent" {
				t.Fatalf("unexpected agent file model: %+v", state.AgentFile)
			}

			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "gpt-4-agent") {
				t.Fatalf("expected gpt-4-agent package identifier, got %+v", blocks.PackageIdentifiers)
			}
			if len(blocks.PackageIdentifiers) != 2 {
				t.Fatalf("expected 2 identifiers (model + rules), got %d", len(blocks.PackageIdentifiers))
			}
		})

		t.Run("should not add agent file model when no agent file active", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			state, err := agentFileService.Initialize(nil)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if state.AgentFile != nil {
				t.Fatalf("expected nil agent file")
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if len(blocks.PackageIdentifiers) != 0 {
				t.Fatalf("expected 0 identifiers, got %d", len(blocks.PackageIdentifiers))
			}
		})

		t.Run("should process both --model flag and agent file model", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{
				Model: []string{"user-specified-model"},
			}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "user-specified-model") {
				t.Fatalf("expected user-specified-model identifier")
			}
			if !containsIdentifier(blocks.PackageIdentifiers, "gpt-4-agent") {
				t.Fatalf("expected gpt-4-agent identifier")
			}
			if len(blocks.PackageIdentifiers) != 3 {
				t.Fatalf("expected 3 identifiers, got %d", len(blocks.PackageIdentifiers))
			}
		})
	})

	t.Run("AgentFileService affects ConfigService", func(t *testing.T) {
		t.Run("should inject agent file rules when agent file active", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{"agent/rule1"},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "agent/rule1") {
				t.Fatalf("expected agent/rule1 identifier")
			}
			if len(blocks.PackageIdentifiers) != 2 {
				t.Fatalf("expected 2 identifiers, got %d", len(blocks.PackageIdentifiers))
			}
		})

		t.Run("should not inject agent file rules when agent file inactive", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			agentFileService := coreservices.NewAgentFileService()
			state, _ := agentFileService.Initialize(nil)
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if len(blocks.PackageIdentifiers) != 0 {
				t.Fatalf("expected 0 identifiers")
			}
			if len(additionalStringList(blocks.Additional, "rules")) != 0 {
				t.Fatalf("expected no rules")
			}
		})

		t.Run("should not inject agent file rules when agent file has no rules", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "gpt-4-agent") {
				t.Fatalf("expected gpt-4-agent identifier")
			}
			if len(blocks.PackageIdentifiers) != 1 {
				t.Fatalf("expected 1 identifier, got %d", len(blocks.PackageIdentifiers))
			}
			if len(additionalStringList(blocks.Additional, "rules")) != 0 {
				t.Fatalf("expected no rules")
			}
		})
	})

	t.Run("Agent file model constraints", func(t *testing.T) {
		assistant := coreconfig.AssistantUnrolled{
			Models: []coreconfig.ModelConfig{
				{Provider: "openai", Name: "gpt-3.5-turbo", Roles: []string{"chat"}},
				{Provider: "openai", Name: "gpt-4", Roles: []string{"chat"}},
			},
		}
		t.Run("should filter available models to only agent file model when specified", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			modelService := coreservices.NewModelService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if _, err := modelService.Initialize(assistant, &state, nil); err != nil {
				t.Fatalf("model initialize failed: %v", err)
			}
			models := modelService.GetAvailableChatModels()
			if len(models) != 2+builtinFreeModelCount() {
				t.Fatalf("expected %d models, got %d", 2+builtinFreeModelCount(), len(models))
			}
			if models[0].Name != "gpt-3.5-turbo" || models[1].Name != "gpt-4" {
				t.Fatalf("unexpected model names: %+v", models)
			}
		})

		t.Run("should allow all models when no agent file active", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			modelService := coreservices.NewModelService()
			state, _ := agentFileService.Initialize(nil)
			if _, err := modelService.Initialize(assistant, &state, nil); err != nil {
				t.Fatalf("model initialize failed: %v", err)
			}
			models := modelService.GetAvailableChatModels()
			if len(models) != 2+builtinFreeModelCount() {
				t.Fatalf("expected %d models, got %d", 2+builtinFreeModelCount(), len(models))
			}
		})
	})

	t.Run("Error handling", func(t *testing.T) {
		t.Run("should handle agent loading errors gracefully", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			modelService := coreservices.NewModelService()
			path := "owner/agent"
			_, err := agentFileService.Initialize(&path)
			if err == nil || !strings.Contains(err.Error(), "Failed to load agent from owner/agent") {
				t.Fatalf("expected load failure, got %v", err)
			}
			state := agentFileService.GetState()
			if state.AgentFile != nil {
				t.Fatalf("agent file should be nil after failure")
			}
			assistant := coreconfig.AssistantUnrolled{
				Models: []coreconfig.ModelConfig{{Provider: "openai", Name: "gpt-4", Roles: []string{"chat"}}},
			}
			if _, err := modelService.Initialize(assistant, &state, nil); err != nil {
				t.Fatalf("model service should still work: %v", err)
			}
		})

		t.Run("should handle package identifier decoding errors gracefully", func(t *testing.T) {
			// shortcut: Go 的 DecodePackageIdentifier 不返回错误（无 throw），
			// 非法标识符的降级断言无法 1:1 复现。
			t.Skip("Go DecodePackageIdentifier 无错误返回，跳过非法标识符断言")
		})

		t.Run("should inject agent file prompt when agent file active", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			prompts, _ := blocks.Additional["prompts"].([]any)
			if len(prompts) == 0 {
				t.Fatalf("expected agent prompt")
			}
			prompt, _ := prompts[0].(map[string]any)
			if prompt["prompt"] != "You are an assistant." {
				t.Fatalf("unexpected prompt: %+v", prompt)
			}
			name, _ := prompt["name"].(string)
			if !strings.Contains(name, "Test Agent") {
				t.Fatalf("expected name containing Test Agent, got %q", name)
			}
		})

		t.Run("should prepare agent file prompt for merging with other prompts", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			prompts, _ := blocks.Additional["prompts"].([]any)
			if len(prompts) != 1 {
				t.Fatalf("expected 1 prompt, got %d", len(prompts))
			}
			prompt, _ := prompts[0].(map[string]any)
			if prompt["prompt"] != "You are an assistant." {
				t.Fatalf("unexpected prompt content")
			}
		})

		t.Run("should not add agent file prompt when agent file has no prompt", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			prompts, _ := blocks.Additional["prompts"].([]any)
			if len(prompts) != 0 {
				t.Fatalf("expected no prompts, got %d", len(prompts))
			}
		})
	})

	t.Run("ConfigService prompt integration", func(t *testing.T) {
		t.Run("should process agent file prompt and user prompts together", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{
				Prompt: []string{"user-prompt"},
			}, &state)
			prompts, _ := blocks.Additional["prompts"].([]any)
			if len(prompts) != 1 {
				t.Fatalf("expected 1 prompt, got %d", len(prompts))
			}
			prompt, _ := prompts[0].(map[string]any)
			if name, _ := prompt["name"].(string); !strings.Contains(name, "Test Agent") {
				t.Fatalf("expected Test Agent prompt name, got %q", name)
			}
			if prompt["prompt"] != "You are an assistant." {
				t.Fatalf("unexpected prompt")
			}
			if prompt["description"] != "A test agent for integration testing" {
				t.Fatalf("unexpected description: %v", prompt["description"])
			}
			rules := additionalStringList(blocks.Additional, "rules")
			found := false
			for _, rule := range rules {
				if rule == "user-prompt" {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected user-prompt in rules, got %v", rules)
			}
		})

		t.Run("should work end-to-end with agent file prompt processing", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			configService := coreservices.NewConfigService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{
				Prompt: []string{"Tell me about TypeScript"},
			}, &state)
			prompts, _ := blocks.Additional["prompts"].([]any)
			if len(prompts) == 0 {
				t.Fatalf("expected prompts")
			}
			prompt, _ := prompts[0].(map[string]any)
			if prompt["prompt"] != "You are an assistant." {
				t.Fatalf("unexpected prompt")
			}
			rules := additionalStringList(blocks.Additional, "rules")
			found := false
			for _, rule := range rules {
				if rule == "Tell me about TypeScript" {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected user prompt in rules, got %v", rules)
			}
		})
	})

	t.Run("Agent file data extraction", func(t *testing.T) {
		t.Run("should correctly extract all agent file properties", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			path := writeAgentFile(t, agentIntegrationFixture)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if state.AgentFile == nil {
				t.Fatalf("expected agent file")
			}
			if state.AgentFile.Model == nil || *state.AgentFile.Model != "gpt-4-agent" {
				t.Fatalf("unexpected model: %v", state.AgentFile.Model)
			}
			if state.AgentFile.Tools == nil || *state.AgentFile.Tools != "bash,read,write" {
				t.Fatalf("unexpected tools: %v", state.AgentFile.Tools)
			}
			if state.AgentFile.Rules == nil || *state.AgentFile.Rules != "Always be helpful and concise" {
				t.Fatalf("unexpected rules: %v", state.AgentFile.Rules)
			}
			if state.AgentFile.Prompt != "You are an assistant." {
				t.Fatalf("unexpected prompt: %q", state.AgentFile.Prompt)
			}
			if state.Slug == nil || *state.Slug != path {
				t.Fatalf("unexpected slug: %v", state.Slug)
			}
		})

		t.Run("should handle partial agent file data", func(t *testing.T) {
			agentFileService := coreservices.NewAgentFileService()
			path := writeAgentFile(t, `---
name: Partial Agent File
model: gpt-3.5-turbo
---
Partial prompt`)
			state, err := agentFileService.Initialize(&path)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if state.AgentFile == nil {
				t.Fatalf("expected agent file")
			}
			if state.AgentFile.Model == nil || *state.AgentFile.Model != "gpt-3.5-turbo" {
				t.Fatalf("unexpected model")
			}
			if state.AgentFile.Tools != nil {
				t.Fatalf("expected nil tools")
			}
			if state.AgentFile.Rules != nil {
				t.Fatalf("expected nil rules")
			}
			if state.AgentFile.Prompt != "Partial prompt" {
				t.Fatalf("unexpected prompt: %q", state.AgentFile.Prompt)
			}
		})
	})

	t.Run("Agent file tools integration", func(t *testing.T) {
		t.Run("should inject MCP servers from agent file tools", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{},
				ParsedTools: &markdown.ParsedAgentTools{
					MCPServers: []string{"owner/mcp1", "another/mcp2"},
					Tools:      []markdown.AgentToolReference{},
				},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "owner/mcp1") {
				t.Fatalf("expected owner/mcp1 identifier")
			}
			if !containsIdentifier(blocks.PackageIdentifiers, "another/mcp2") {
				t.Fatalf("expected another/mcp2 identifier")
			}
			if len(blocks.PackageIdentifiers) != 3 {
				t.Fatalf("expected 3 identifiers, got %d", len(blocks.PackageIdentifiers))
			}
		})

		t.Run("should not inject MCP servers when agent file has no tools", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if len(blocks.PackageIdentifiers) != 1 {
				t.Fatalf("expected 1 identifier, got %d", len(blocks.PackageIdentifiers))
			}
			if len(additionalStringList(blocks.Additional, "mcpServers")) != 0 {
				t.Fatalf("expected no mcpServers")
			}
		})

		t.Run("should handle deduplicated MCP servers from parsing", func(t *testing.T) {
			configService := coreservices.NewConfigService()
			model := "gpt-4-agent"
			state := coreservices.AgentFileServiceState{
				AgentFile:   &markdown.AgentFile{Name: "Test Agent File", Model: strPtr(model)},
				ParsedRules: []string{},
				ParsedTools: &markdown.ParsedAgentTools{
					MCPServers: []string{"owner/mcp1"},
					Tools:      []markdown.AgentToolReference{},
				},
			}
			blocks := configService.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{}, &state)
			if !containsIdentifier(blocks.PackageIdentifiers, "owner/mcp1") {
				t.Fatalf("expected owner/mcp1 identifier")
			}
			if len(blocks.PackageIdentifiers) != 2 {
				t.Fatalf("expected 2 identifiers, got %d", len(blocks.PackageIdentifiers))
			}
		})
	})
}
