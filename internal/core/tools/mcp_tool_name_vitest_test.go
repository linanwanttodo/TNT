// MCP 工具名规则测试，逐条对应 TS 的 mcpToolName.vitest.ts。
// 来源：core/tools/mcpToolName.vitest.ts
package tools

import (
	"regexp"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func createMcpServer(name string) core.MCPServerStatus {
	return core.MCPServerStatus{
		TransportOptions:    core.TransportOptions{Name: name, ID: "", Type: "sse", URL: ""},
		Status:              "connected",
		Errors:              []string{},
		Infos:               []string{},
		Prompts:             []core.MCPPrompt{},
		Tools:               []core.MCPTool{},
		Resources:           []core.MCPResource{},
		ResourceTemplates:   []core.MCPResourceTemplate{},
		IsProtectedResource: false,
	}
}

func createMCPTool(name string) core.MCPTool {
	return core.MCPTool{
		Name:        name,
		InputSchema: core.MCPInputSchema{Type: "object"},
	}
}

func TestGetMCPToolName(t *testing.T) {
	cases := []struct {
		name       string
		server     string
		tool       string
		want       string
		alnumOnly  bool
		noDoubleUs bool
	}{
		{name: "adds prefix when not present", server: "Github", tool: "create_pull_request", want: "github_create_pull_request"},
		{name: "preserves name already prefixed", server: "Github", tool: "github_create_pull_request", want: "github_create_pull_request"},
		{name: "server names with spaces", server: "Azure DevOps", tool: "create_pipeline", want: "azure_devops_create_pipeline"},
		{name: "mixed case server names", server: "GitLab", tool: "create_merge_request", want: "gitlab_create_merge_request"},
		{name: "parentheses", server: "Linear MCP (SSE)", tool: "create_issue", want: "linear_mcp_sse_create_issue", alnumOnly: true},
		{name: "dots and other specials", server: "My.Server@Test!", tool: "test_action", want: "my_server_test_test_action", alnumOnly: true},
		{name: "multiple consecutive specials", server: "Server@@##Name", tool: "action", want: "server_name_action", alnumOnly: true},
		{name: "hyphens", server: "My-Server-Name", tool: "test_action", want: "my_server_name_test_action", alnumOnly: true},
		{name: "multiple consecutive underscores", server: "Linear__MCP", tool: "create_issue", want: "linear_mcp_create_issue", alnumOnly: true, noDoubleUs: true},
	}

	alnum := regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	doubleUs := regexp.MustCompile(`__`)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GetMCPToolName(createMcpServer(tc.server), createMCPTool(tc.tool))
			if tc.alnumOnly && !alnum.MatchString(got) {
				t.Fatalf("result %q must contain only alphanumeric characters and underscores", got)
			}
			if tc.noDoubleUs && doubleUs.MatchString(got) {
				t.Fatalf("result %q must not contain double underscores", got)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
