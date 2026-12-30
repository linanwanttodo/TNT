// config.yaml 的 MCP server cwd 配置校验测试。
//
// 来源：core/config/yaml/loadYaml.vitest.ts
package yaml

import "testing"

func TestValidateConfigYamlAcceptsValidMcpCwd(t *testing.T) {
	config := AssistantUnrolled{
		Name:    "test-agent",
		Version: "1.0.0",
		McpServers: []MCPServer{
			{
				Name:              "test-server",
				Command:           "node",
				Args:              []string{"server.js"},
				Env:               map[string]string{"NODE_ENV": "production"},
				Cwd:               "/path/to/project",
				ConnectionTimeout: 5000,
			},
		},
	}
	if errors := ValidateConfigYaml(config); len(errors) != 0 {
		t.Fatalf("unexpected errors: %+v", errors)
	}
}

func TestValidateConfigYamlAcceptsMcpWithoutCwd(t *testing.T) {
	config := AssistantUnrolled{
		Name:    "test-agent",
		Version: "1.0.0",
		McpServers: []MCPServer{
			{Name: "test-server", Command: "python", Args: []string{"-m", "server"}},
		},
	}
	if errors := ValidateConfigYaml(config); len(errors) != 0 {
		t.Fatalf("unexpected errors: %+v", errors)
	}
}

func TestValidateConfigYamlAcceptsRelativeCwd(t *testing.T) {
	config := AssistantUnrolled{
		Name:    "test-agent",
		Version: "1.0.0",
		McpServers: []MCPServer{
			{Name: "test-server", Command: "cargo", Args: []string{"run"}, Cwd: "./rust-project"},
		},
	}
	if errors := ValidateConfigYaml(config); len(errors) != 0 {
		t.Fatalf("unexpected errors: %+v", errors)
	}
}

func TestValidateConfigYamlAcceptsEmptyCwd(t *testing.T) {
	config := AssistantUnrolled{
		Name:    "test-agent",
		Version: "1.0.0",
		McpServers: []MCPServer{
			{Name: "test-server", Command: "deno", Args: []string{"run", "server.ts"}, Cwd: ""},
		},
	}
	if errors := ValidateConfigYaml(config); len(errors) != 0 {
		t.Fatalf("unexpected errors: %+v", errors)
	}
}

func TestValidateConfigYamlCommonMcpPatterns(t *testing.T) {
	configs := []struct {
		name   string
		server MCPServer
	}{
		{
			"Local project MCP server",
			MCPServer{Name: "project-mcp", Command: "npm", Args: []string{"run", "mcp-server"}, Cwd: "/Users/developer/my-project"},
		},
		{
			"Python MCP with virtual environment",
			MCPServer{Name: "python-mcp", Command: "python", Args: []string{"-m", "my_mcp_server"}, Env: map[string]string{"PYTHONPATH": "./src"}, Cwd: "/home/user/python-project"},
		},
		{
			"Relative path MCP server",
			MCPServer{Name: "relative-mcp", Command: "node", Args: []string{"index.js"}, Cwd: "../mcp-servers/filesystem"},
		},
	}
	for _, tc := range configs {
		config := AssistantUnrolled{Name: "test-agent", Version: "1.0.0", McpServers: []MCPServer{tc.server}}
		if errors := ValidateConfigYaml(config); len(errors) != 0 {
			t.Fatalf("%s: unexpected errors: %+v", tc.name, errors)
		}
	}
}
