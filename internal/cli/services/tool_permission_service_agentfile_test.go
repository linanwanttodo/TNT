// ToolPermissionService 与 agent 文件的集成：无解析工具时全允许、MCP 服务器工具
// 精确/整包允许、内置工具白名单、agent 策略优先于运行时覆盖。
// 来源：extensions/cli/src/services/ToolPermissionService.agentfile.test.ts
package services

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

func agentFileState(parsedTools any) *coreservices.AgentFileServiceState {
	return &coreservices.AgentFileServiceState{
		AgentFile:   &markdown.AgentFile{Name: "test-agent"},
		Slug:        strPtr("test-slug"),
		ParsedTools: parsedTools,
	}
}

func mcpStateWithConnections(connections ...coreservices.MCPConnectionInfo) *coreservices.MCPServiceState {
	return &coreservices.MCPServiceState{
		Connections: connections,
		Tools:       []coreservices.MCPTool{},
		Prompts:     []coreservices.MCPPrompt{},
	}
}

func mcpConnection(slug string, toolNames ...string) coreservices.MCPConnectionInfo {
	toolList := make([]coreservices.MCPTool, len(toolNames))
	for index, name := range toolNames {
		toolList[index] = coreservices.MCPTool{"name": name}
	}
	return coreservices.MCPConnectionInfo{
		Config:   coreservices.MCPServerConfig{SourceSlug: slug},
		Status:   "connected",
		Tools:    toolList,
		Prompts:  []coreservices.MCPPrompt{},
		Warnings: []string{},
	}
}

func TestToolPermissionServiceAgentFile(t *testing.T) {
	t.Run("generateAgentFilePolicies - No parsed tools", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()

		t.Run("allows all tools when parsedTools is null", func(t *testing.T) {
			state := agentFileState(nil)
			policies := service.GenerateAgentFilePolicies(state, nil)
			want := []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}
			if len(policies) != 1 || !reflect.DeepEqual(policies[0], want[0]) {
				t.Fatalf("expected %+v, got %+v", want, policies)
			}
		})

		t.Run("allows all tools when agentFileServiceState is undefined", func(t *testing.T) {
			policies := service.GenerateAgentFilePolicies(nil, nil)
			if len(policies) != 1 || policies[0].Tool != "*" || policies[0].Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow, got %+v", policies)
			}
		})
	})

	t.Run("generateAgentFilePolicies - With MCP servers", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()

		t.Run("allows specific MCP tools when explicitly listed", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools: []markdown.AgentToolReference{
					{MCPServer: "owner/mcp-server", ToolName: "specific_tool"},
				},
			})
			mcpState := mcpStateWithConnections(mcpConnection("owner/mcp-server", "specific_tool", "other_tool", "another_tool"))

			policies := service.GenerateAgentFilePolicies(state, mcpState)
			if !hasPolicy(policies, "specific_tool", permissions.PermissionAllow) {
				t.Fatalf("expected specific_tool allow")
			}
			if !hasPolicy(policies, "other_tool", permissions.PermissionExclude) {
				t.Fatalf("expected other_tool exclude")
			}
			if !hasPolicy(policies, "another_tool", permissions.PermissionExclude) {
				t.Fatalf("expected another_tool exclude")
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("allows all tools from MCP server when server is listed without specific tools", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools: []markdown.AgentToolReference{
					{MCPServer: "owner/mcp-server"},
				},
			})
			mcpState := mcpStateWithConnections(mcpConnection("owner/mcp-server", "tool1", "tool2", "tool3"))

			policies := service.GenerateAgentFilePolicies(state, mcpState)
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("handles multiple MCP servers with mixed specific and blanket access", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/server1", "owner/server2"},
				Tools: []markdown.AgentToolReference{
					{MCPServer: "owner/server1", ToolName: "specific_tool"},
					{MCPServer: "owner/server2"},
				},
			})
			mcpState := mcpStateWithConnections(
				mcpConnection("owner/server1", "specific_tool", "other_tool"),
				mcpConnection("owner/server2", "tool_a", "tool_b"),
			)

			policies := service.GenerateAgentFilePolicies(state, mcpState)
			if !hasPolicy(policies, "specific_tool", permissions.PermissionAllow) {
				t.Fatalf("expected specific_tool allow")
			}
			if !hasPolicy(policies, "other_tool", permissions.PermissionExclude) {
				t.Fatalf("expected other_tool exclude")
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("handles MCP server not found in connections", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/missing-server"},
				Tools: []markdown.AgentToolReference{
					{MCPServer: "owner/missing-server", ToolName: "specific_tool"},
				},
			})
			mcpState := mcpStateWithConnections()

			policies := service.GenerateAgentFilePolicies(state, mcpState)
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})
	})

	t.Run("generateAgentFilePolicies - With built-in tools", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()

		t.Run("allows only specific built-in tools when listed", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{},
				Tools: []markdown.AgentToolReference{
					{ToolName: "Bash"},
					{ToolName: "Read"},
				},
			})
			policies := service.GenerateAgentFilePolicies(state, nil)
			if !hasPolicy(policies, "Bash", permissions.PermissionAllow) || !hasPolicy(policies, "Read", permissions.PermissionAllow) {
				t.Fatalf("expected Bash and Read allow")
			}
			for _, toolName := range tools.BuiltInToolNamesList {
				if toolName == "Bash" || toolName == "Read" {
					continue
				}
				if !hasPolicy(policies, toolName, permissions.PermissionExclude) {
					t.Fatalf("expected %s exclude", toolName)
				}
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("allows all built-in tools when allBuiltIn is true", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{},
				Tools:      []markdown.AgentToolReference{},
				AllBuiltIn: true,
			})
			policies := service.GenerateAgentFilePolicies(state, nil)
			for _, policy := range policies {
				if policy.Permission == permissions.PermissionExclude {
					t.Fatalf("expected no exclude policies, got %+v", policy)
				}
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("excludes built-in tools when MCP servers are present but allBuiltIn is false", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools:      []markdown.AgentToolReference{{MCPServer: "owner/mcp-server"}},
			})
			mcpState := mcpStateWithConnections(mcpConnection("owner/mcp-server", "mcp_tool"))
			policies := service.GenerateAgentFilePolicies(state, mcpState)
			for _, toolName := range tools.BuiltInToolNamesList {
				if !hasPolicy(policies, toolName, permissions.PermissionExclude) {
					t.Fatalf("expected %s exclude", toolName)
				}
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("allows both built-in tools and MCP tools when both are specified", func(t *testing.T) {
			state := agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools: []markdown.AgentToolReference{
					{ToolName: "Bash"},
					{ToolName: "Read"},
					{MCPServer: "owner/mcp-server", ToolName: "mcp_tool"},
				},
			})
			mcpState := mcpStateWithConnections(mcpConnection("owner/mcp-server", "mcp_tool", "other_mcp_tool"))
			policies := service.GenerateAgentFilePolicies(state, mcpState)
			if !hasPolicy(policies, "mcp_tool", permissions.PermissionAllow) ||
				!hasPolicy(policies, "other_mcp_tool", permissions.PermissionExclude) ||
				!hasPolicy(policies, "Bash", permissions.PermissionAllow) ||
				!hasPolicy(policies, "Read", permissions.PermissionAllow) {
				t.Fatalf("expected mcp and built-in policies")
			}
			for _, toolName := range tools.BuiltInToolNamesList {
				if toolName == "Bash" || toolName == "Read" {
					continue
				}
				if !hasPolicy(policies, toolName, permissions.PermissionExclude) {
					t.Fatalf("expected %s exclude", toolName)
				}
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})
	})

	t.Run("initializeSync with agent file", func(t *testing.T) {
		t.Run("uses agent file policies when agent file is present with no parsed tools", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(nil, agentFileState(nil), nil)
			policies := state.Permissions.Policies
			if len(policies) != 1 || policies[0].Tool != "*" || policies[0].Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow, got %+v", policies)
			}
		})

		t.Run("uses agent file policies when agent file is present with parsed tools", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(nil, agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{},
				Tools:      []markdown.AgentToolReference{{ToolName: "Bash"}},
			}), nil)
			policies := state.Permissions.Policies
			if !hasPolicy(policies, "Bash", permissions.PermissionAllow) {
				t.Fatalf("expected Bash allow")
			}
			for _, toolName := range tools.BuiltInToolNamesList {
				if toolName == "Bash" {
					continue
				}
				if !hasPolicy(policies, toolName, permissions.PermissionExclude) {
					t.Fatalf("expected %s exclude", toolName)
				}
			}
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("uses normal resolution when agent file is not present", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(nil, nil, nil)
			policies := state.Permissions.Policies
			if len(policies) <= 1 {
				t.Fatalf("expected normal policies, got %+v", policies)
			}
			if len(policies) == 1 && policies[0].Tool == "*" && policies[0].Permission == permissions.PermissionAllow {
				t.Fatalf("should not be just wildcard allow")
			}
		})

		t.Run("prioritizes agent file over runtime overrides", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Allow:   []string{"Bash", "Write"},
				Exclude: []string{"Read"},
			}, agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{},
				Tools:      []markdown.AgentToolReference{{ToolName: "Read"}},
			}), nil)
			policies := state.Permissions.Policies
			if !hasPolicy(policies, "Read", permissions.PermissionAllow) {
				t.Fatalf("agent file should allow Read")
			}
			if !hasPolicy(policies, "Bash", permissions.PermissionExclude) {
				t.Fatalf("Bash should be excluded by agent file")
			}
		})
	})

	t.Run("Edge cases and boundary conditions", func(t *testing.T) {
		t.Run("handles empty parsed tools arrays - allows everything", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			policies := service.GenerateAgentFilePolicies(agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{},
				Tools:      []markdown.AgentToolReference{},
			}), nil)
			if len(policies) != 1 || policies[0].Tool != "*" || policies[0].Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow, got %+v", policies)
			}
		})

		t.Run("handles MCP state with empty connections array", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			policies := service.GenerateAgentFilePolicies(agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools:      []markdown.AgentToolReference{{MCPServer: "owner/mcp-server", ToolName: "specific_tool"}},
			}), mcpStateWithConnections())
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})

		t.Run("handles MCP state being undefined", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			policies := service.GenerateAgentFilePolicies(agentFileState(&markdown.ParsedAgentTools{
				MCPServers: []string{"owner/mcp-server"},
				Tools:      []markdown.AgentToolReference{{MCPServer: "owner/mcp-server", ToolName: "specific_tool"}},
			}), nil)
			last := policies[len(policies)-1]
			if last.Tool != "*" || last.Permission != permissions.PermissionAllow {
				t.Fatalf("expected wildcard allow last, got %+v", last)
			}
		})
	})
}
