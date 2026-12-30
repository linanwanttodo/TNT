// 来源：packages/config-yaml/src/markdown/agentFiles.vitest.ts
package markdown

import (
	"reflect"
	"strings"
	"testing"
)

const exampleAgent = `---
name: Example Agent / Agent File
description: Trying to wrap my head around what are these files
model: anthropic/claude-sonnet-4
tools: linear-mcp, sentry-mcp:read-alerts, Read, Glob, Bash(git diff:*)
rules: org/rule1, org/rule2
---
This is the prompt`

const minimalExampleAgent = `---
name: Minimal Agent File
---
Just a simple prompt`

func TestParseAgentFile(t *testing.T) {
	t.Run("parses complete agent file", func(t *testing.T) {
		result, err := ParseAgentFile(exampleAgent)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Example Agent / Agent File" ||
			result.Description == nil || *result.Description != "Trying to wrap my head around what are these files" ||
			result.Model == nil || *result.Model != "anthropic/claude-sonnet-4" ||
			result.Tools == nil || *result.Tools != "linear-mcp, sentry-mcp:read-alerts, Read, Glob, Bash(git diff:*)" ||
			result.Rules == nil || *result.Rules != "org/rule1, org/rule2" ||
			result.Prompt != "This is the prompt" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("parses minimal agent file", func(t *testing.T) {
		result, err := ParseAgentFile(minimalExampleAgent)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Minimal Agent File" || result.Prompt != "Just a simple prompt" {
			t.Fatalf("result = %#v", result)
		}
		if result.Description != nil || result.Model != nil || result.Tools != nil || result.Rules != nil {
			t.Fatalf("optional fields should be nil: %#v", result)
		}
	})

	t.Run("throws when name missing", func(t *testing.T) {
		_, err := ParseAgentFile("---\ndescription: Missing name field\n---\nThis should fail")
		if err == nil || !strings.Contains(err.Error(), "Agent file must contain YAML frontmatter with a 'name' field") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("throws when no frontmatter", func(t *testing.T) {
		_, err := ParseAgentFile("This is just markdown without frontmatter")
		if err == nil || !strings.Contains(err.Error(), "Agent file must contain YAML frontmatter with a 'name' field") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("throws with invalid YAML syntax", func(t *testing.T) {
		_, err := ParseAgentFile("---\nname: [invalid: yaml: syntax\n---\nThis should fail")
		if err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("empty frontmatter with name", func(t *testing.T) {
		result, err := ParseAgentFile("---\nname: Empty Test\n---")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Empty Test" || result.Prompt != "" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("multiline prompts", func(t *testing.T) {
		result, err := ParseAgentFile("---\nname: Multiline Test\n---\nLine 1\nLine 2\n\nLine 4 with gap")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Prompt != "Line 1\nLine 2\n\nLine 4 with gap" {
			t.Fatalf("prompt = %q", result.Prompt)
		}
	})

	t.Run("prompts with --- in content", func(t *testing.T) {
		result, err := ParseAgentFile("---\nname: Dashed Content\n---\nThis has --- in the middle\nAnd more content after")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Prompt != "This has --- in the middle\nAnd more content after" {
			t.Fatalf("prompt = %q", result.Prompt)
		}
	})

	t.Run("extra frontmatter fields allowed", func(t *testing.T) {
		result, err := ParseAgentFile("---\nname: Extra Fields Test\nextraField: should be ignored by schema\n---\nPrompt content")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Extra Fields Test" || result.Prompt != "Prompt content" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("rejects non-string name", func(t *testing.T) {
		_, err := ParseAgentFile("---\nname: 123\n---\nPrompt")
		if err == nil || !strings.Contains(err.Error(), "Invalid agent file frontmatter") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("empty name string", func(t *testing.T) {
		_, err := ParseAgentFile("---\nname: \"\"\n---\nPrompt")
		if err == nil || !strings.Contains(err.Error(), "Agent file must contain YAML frontmatter with a 'name' field") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("null name", func(t *testing.T) {
		_, err := ParseAgentFile("---\nname: null\n---\nPrompt")
		if err == nil || !strings.Contains(err.Error(), "Agent file must contain YAML frontmatter with a 'name' field") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("windows line endings", func(t *testing.T) {
		result, err := ParseAgentFile(strings.ReplaceAll(exampleAgent, "\n", "\r\n"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Example Agent / Agent File" || result.Prompt != "This is the prompt" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("mixed line endings", func(t *testing.T) {
		result, err := ParseAgentFile("---\r\nname: Mixed\n---\r\nPrompt content\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Name != "Mixed" || result.Prompt != "Prompt content" {
			t.Fatalf("result = %#v", result)
		}
	})
}

func TestSerializeAgentFile(t *testing.T) {
	t.Run("complete roundtrip", func(t *testing.T) {
		agentFile := AgentFile{
			Name:        "Test Agent File",
			Description: stringPtr("A test agent file"),
			Model:       stringPtr("anthropic/claude-sonnet-4-5"),
			Tools:       stringPtr("tool1, tool2"),
			Rules:       stringPtr("rule1, rule2"),
			Prompt:      "This is the test prompt",
		}
		serialized := SerializeAgentFile(agentFile)
		parsed, err := ParseAgentFile(serialized)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(parsed, agentFile) {
			t.Fatalf("parsed = %#v", parsed)
		}
	})

	t.Run("minimal roundtrip", func(t *testing.T) {
		agentFile := AgentFile{Name: "Minimal", Prompt: "Prompt"}
		serialized := SerializeAgentFile(agentFile)
		parsed, err := ParseAgentFile(serialized)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(parsed, agentFile) {
			t.Fatalf("parsed = %#v", parsed)
		}
	})

	t.Run("filters nil values", func(t *testing.T) {
		result := SerializeAgentFile(AgentFile{Name: "Test", Model: stringPtr("gpt-4"), Prompt: "Prompt"})
		for _, absent := range []string{"description", "tools", "rules"} {
			if strings.Contains(result, absent) {
				t.Errorf("result should not contain %q: %s", absent, result)
			}
		}
		if !strings.Contains(result, "model: gpt-4") {
			t.Errorf("result missing model: %s", result)
		}
	})

	t.Run("empty prompt", func(t *testing.T) {
		serialized := SerializeAgentFile(AgentFile{Name: "Test", Prompt: ""})
		parsed, err := ParseAgentFile(serialized)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Prompt != "" {
			t.Fatalf("prompt = %q", parsed.Prompt)
		}
	})

	t.Run("multiline prompt", func(t *testing.T) {
		agentFile := AgentFile{Name: "Test", Prompt: "Line 1\nLine 2\n\nLine 4"}
		serialized := SerializeAgentFile(agentFile)
		parsed, err := ParseAgentFile(serialized)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Prompt != agentFile.Prompt {
			t.Fatalf("prompt = %q", parsed.Prompt)
		}
	})

	t.Run("roundtrip consistency", func(t *testing.T) {
		parsed, err := ParseAgentFile(exampleAgent)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		reparsed, err := ParseAgentFile(SerializeAgentFile(parsed))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(reparsed, parsed) {
			t.Fatalf("reparsed = %#v", reparsed)
		}
	})
}

func ptr(s string) *string { return &s }

func TestParseAgentFileTools(t *testing.T) {
	t.Run("undefined tools", func(t *testing.T) {
		result, err := ParseAgentFileTools(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(result, ParsedAgentTools{Tools: []AgentToolReference{}, MCPServers: []string{}, AllBuiltIn: false}) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("empty tools string", func(t *testing.T) {
		for _, input := range []string{"", "   "} {
			result, err := ParseAgentFileTools(ptr(input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(result.Tools) != 0 || len(result.MCPServers) != 0 || result.AllBuiltIn {
				t.Fatalf("result = %#v", result)
			}
		}
	})

	validCases := []struct {
		name  string
		input string
		want  ParsedAgentTools
	}{
		{
			name:  "built-in tools",
			input: "bash, read, edit",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{ToolName: "bash"}, {ToolName: "read"}, {ToolName: "edit"}},
				MCPServers: []string{},
			},
		},
		{
			name:  "built_in keyword",
			input: "built_in",
			want:  ParsedAgentTools{Tools: []AgentToolReference{}, MCPServers: []string{}, AllBuiltIn: true},
		},
		{
			name:  "built_in with other tools",
			input: "built_in, owner/package",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "owner/package"}},
				MCPServers: []string{"owner/package"},
				AllBuiltIn: true,
			},
		},
		{
			name:  "mixed tools with built_in",
			input: "built_in, anmcp/serverslug:a_tool, asecond/mcpserver",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "anmcp/serverslug", ToolName: "a_tool"},
					{MCPServer: "asecond/mcpserver"},
				},
				MCPServers: []string{"anmcp/serverslug", "asecond/mcpserver"},
				AllBuiltIn: true,
			},
		},
		{
			name:  "deduplicate MCP servers",
			input: "owner/package:tool1, owner/package:tool2, owner/package, other/server",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "owner/package", ToolName: "tool1"},
					{MCPServer: "owner/package", ToolName: "tool2"},
					{MCPServer: "owner/package"},
					{MCPServer: "other/server"},
				},
				MCPServers: []string{"owner/package", "other/server"},
			},
		},
		{
			name:  "extra whitespace",
			input: "  owner/package:tool1  ,   bash  ,  other/server  ",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "owner/package", ToolName: "tool1"},
					{ToolName: "bash"},
					{MCPServer: "other/server"},
				},
				MCPServers: []string{"owner/package", "other/server"},
			},
		},
		{
			name:  "empty tool names and entries",
			input: "owner/package:tool1, , owner/package:, bash",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "owner/package", ToolName: "tool1"},
					{MCPServer: "owner/package", ToolName: ""},
					{ToolName: "bash"},
				},
				MCPServers: []string{"owner/package"},
			},
		},
		{
			name:  "HTTPS URL without tool name",
			input: "https://mcp.example.com",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com"}},
				MCPServers: []string{"https://mcp.example.com"},
			},
		},
		{
			name:  "HTTP URL without tool name",
			input: "http://mcp.example.com",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "http://mcp.example.com"}},
				MCPServers: []string{"http://mcp.example.com"},
			},
		},
		{
			name:  "HTTPS URL with port",
			input: "https://mcp.example.com:8080",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com:8080"}},
				MCPServers: []string{"https://mcp.example.com:8080"},
			},
		},
		{
			name:  "HTTPS URL with tool name",
			input: "https://mcp.example.com:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com", ToolName: "tool_name"}},
				MCPServers: []string{"https://mcp.example.com"},
			},
		},
		{
			name:  "HTTP URL with tool name",
			input: "http://mcp.example.com:my_tool",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "http://mcp.example.com", ToolName: "my_tool"}},
				MCPServers: []string{"http://mcp.example.com"},
			},
		},
		{
			name:  "HTTPS URL with port and tool name",
			input: "https://mcp.example.com:8080:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com:8080", ToolName: "tool_name"}},
				MCPServers: []string{"https://mcp.example.com:8080"},
			},
		},
		{
			name:  "URL with path",
			input: "https://api.example.com/mcp",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://api.example.com/mcp"}},
				MCPServers: []string{"https://api.example.com/mcp"},
			},
		},
		{
			name:  "URL with path and tool name",
			input: "https://api.example.com/mcp:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://api.example.com/mcp", ToolName: "tool_name"}},
				MCPServers: []string{"https://api.example.com/mcp"},
			},
		},
		{
			name:  "URL with query parameters",
			input: "https://api.example.com/mcp?key=value",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://api.example.com/mcp?key=value"}},
				MCPServers: []string{"https://api.example.com/mcp?key=value"},
			},
		},
		{
			name:  "URL with query parameters and tool name",
			input: "https://api.example.com/mcp?key=value:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://api.example.com/mcp?key=value", ToolName: "tool_name"}},
				MCPServers: []string{"https://api.example.com/mcp?key=value"},
			},
		},
		{
			name:  "tool names with hyphens",
			input: "https://mcp.example.com:read-alerts",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com", ToolName: "read-alerts"}},
				MCPServers: []string{"https://mcp.example.com"},
			},
		},
		{
			name:  "tool names with mixed alphanumeric and special chars",
			input: "https://mcp.example.com:tool_name-123",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com", ToolName: "tool_name-123"}},
				MCPServers: []string{"https://mcp.example.com"},
			},
		},
		{
			name:  "multiple URL-based MCP references",
			input: "https://mcp1.example.com:tool1, https://mcp2.example.com:tool2",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "https://mcp1.example.com", ToolName: "tool1"},
					{MCPServer: "https://mcp2.example.com", ToolName: "tool2"},
				},
				MCPServers: []string{"https://mcp1.example.com", "https://mcp2.example.com"},
			},
		},
		{
			name:  "mixed URL and slug MCP references",
			input: "https://mcp.example.com:tool1, owner/package:tool2, bash",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "https://mcp.example.com", ToolName: "tool1"},
					{MCPServer: "owner/package", ToolName: "tool2"},
					{ToolName: "bash"},
				},
				MCPServers: []string{"https://mcp.example.com", "owner/package"},
			},
		},
		{
			name:  "deduplicate URL-based MCP servers",
			input: "https://mcp.example.com:tool1, https://mcp.example.com:tool2, https://mcp.example.com",
			want: ParsedAgentTools{
				Tools: []AgentToolReference{
					{MCPServer: "https://mcp.example.com", ToolName: "tool1"},
					{MCPServer: "https://mcp.example.com", ToolName: "tool2"},
					{MCPServer: "https://mcp.example.com"},
				},
				MCPServers: []string{"https://mcp.example.com"},
			},
		},
		{
			name:  "URL-based MCP with built_in keyword",
			input: "built_in, https://mcp.example.com:tool1",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://mcp.example.com", ToolName: "tool1"}},
				MCPServers: []string{"https://mcp.example.com"},
				AllBuiltIn: true,
			},
		},
		{
			name:  "localhost URLs",
			input: "http://localhost:3000",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "http://localhost:3000"}},
				MCPServers: []string{"http://localhost:3000"},
			},
		},
		{
			name:  "localhost URLs with tool name",
			input: "http://localhost:3000:my_tool",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "http://localhost:3000", ToolName: "my_tool"}},
				MCPServers: []string{"http://localhost:3000"},
			},
		},
		{
			name:  "IP address URLs",
			input: "https://192.168.1.1:8080",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://192.168.1.1:8080"}},
				MCPServers: []string{"https://192.168.1.1:8080"},
			},
		},
		{
			name:  "IP address URLs with tool name",
			input: "https://192.168.1.1:8080:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "https://192.168.1.1:8080", ToolName: "tool_name"}},
				MCPServers: []string{"https://192.168.1.1:8080"},
			},
		},
		{
			name:  "valid colon-separated MCP tool reference",
			input: "owner/package:tool_name",
			want: ParsedAgentTools{
				Tools:      []AgentToolReference{{MCPServer: "owner/package", ToolName: "tool_name"}},
				MCPServers: []string{"owner/package"},
			},
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseAgentFileTools(ptr(tc.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(result, tc.want) {
				t.Fatalf("result = %#v\nwant = %#v", result, tc.want)
			}
		})
	}

	t.Run("non-throwing edge cases", func(t *testing.T) {
		for _, input := range []string{"invalid-slug", "invalid/slug/extra", "owner/package:tool, invalid/slug/extra:tool", "owner /package", "my tool"} {
			if _, err := ParseAgentFileTools(ptr(input)); err != nil {
				t.Errorf("ParseAgentFileTools(%q) unexpected error: %v", input, err)
			}
		}
		validSlugs := []string{"owner/package", "owner-name/package-name", "owner.name/package.name", "owner_name/package_name", "owner123/package456"}
		for _, slug := range validSlugs {
			if _, err := ParseAgentFileTools(ptr(slug)); err != nil {
				t.Errorf("slug %q unexpected error: %v", slug, err)
			}
			if _, err := ParseAgentFileTools(ptr(slug + ":tool")); err != nil {
				t.Errorf("slug %q:tool unexpected error: %v", slug, err)
			}
		}
	})

	errorCases := []string{
		"https://mcp.example.com:tool name",
		"https://mcp.example.com:invalid@tool",
		"https://mcp.example.com :tool",
		"owner/slug: tool",
		"owner/slug :tool",
		"owner/slug : tool",
		"owner/slug:my tool",
		"owner /slug:tool",
		"owner/slug:\ttool",
		"owner/slug:\ntool",
		"owner/slug:  tool  ",
		"owner/slug:  tool",
	}
	for _, input := range errorCases {
		t.Run("rejects "+input, func(t *testing.T) {
			if _, err := ParseAgentFileTools(ptr(input)); err == nil {
				t.Fatalf("expected error for %q", input)
			}
		})
	}
}

func TestParseAgentFileRules(t *testing.T) {
	got := ParseAgentFileRules("org/rule1, org/rule2 , ")
	want := []string{"org/rule1", "org/rule2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got = %#v", got)
	}
}
