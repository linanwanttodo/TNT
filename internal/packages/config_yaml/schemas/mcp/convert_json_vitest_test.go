// MCP JSON ↔ YAML 配置转换与环境变量模板互转的移植测试。
//
// 来源：packages/config-yaml/src/schemas/mcp/convertJson.vitest.ts
package mcp

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
)

func strPtr(s string) *string { return &s }

func testAPIKey() string {
	if v := os.Getenv("TNT_TEST_API_KEY"); v != "" {
		return v
	}
	return "test-key"
}

func mustParseJSONConfig(t *testing.T, raw string) McpJsonConfig {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseMcpJsonConfig(decoded)
	if err != nil {
		t.Fatalf("ParseMcpJsonConfig: %v", err)
	}
	return parsed
}

func TestConvertJsonMcpConfigToYamlMcpConfigStdio(t *testing.T) {
	apiKey := testAPIKey()

	tests := []struct {
		name        string
		serverName  string
		config      McpJsonConfig
		wantConfig  MCPServer
		wantWarns   int
		warnContain string
	}{
		{
			name:       "converts basic stdio config",
			serverName: "test-server",
			config:     McpJsonConfig{Command: strPtr("node"), Args: []string{"server.js"}},
			wantConfig: MCPServer{
				Name:    "test-server",
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
				Args:    []string{"server.js"},
			},
		},
		{
			name:       "converts stdio config with all fields",
			serverName: "python-server",
			config: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("python"),
				Args:    []string{"-m", "server"},
				Env:     map[string]string{"API_KEY": apiKey, "DEBUG": "true"},
			},
			wantConfig: MCPServer{
				Name:    "python-server",
				Type:    strPtr("stdio"),
				Command: strPtr("python"),
				Args:    []string{"-m", "server"},
				Env:     map[string]string{"API_KEY": apiKey, "DEBUG": "true"},
			},
		},
		{
			name:       "warns about unsupported envFile",
			serverName: "env-server",
			config: McpJsonConfig{
				Command: strPtr("node"),
				Args:    []string{"server.js"},
				EnvFile: strPtr(".env"),
			},
			wantConfig: MCPServer{
				Name:    "env-server",
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
				Args:    []string{"server.js"},
			},
			wantWarns:   1,
			warnContain: "envFile is not supported",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ConvertJsonMcpConfigToYamlMcpConfig(tt.serverName, tt.config)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(result.YamlConfig, tt.wantConfig) {
				t.Fatalf("yamlConfig=%+v want %+v", result.YamlConfig, tt.wantConfig)
			}
			if len(result.Warnings) != tt.wantWarns {
				t.Fatalf("warnings=%v want %d", result.Warnings, tt.wantWarns)
			}
			if tt.warnContain != "" && !strings.Contains(result.Warnings[0], tt.warnContain) {
				t.Fatalf("warning %q missing %q", result.Warnings[0], tt.warnContain)
			}
		})
	}
}

func TestConvertJsonMcpConfigToYamlMcpConfigFromParsedJSONString(t *testing.T) {
	parsed := mustParseJSONConfig(t, `{"command":"deno","args":["run","server.ts"],"env":{"PORT":"3000"}}`)
	result, err := ConvertJsonMcpConfigToYamlMcpConfig("deno-server", parsed)
	if err != nil {
		t.Fatal(err)
	}
	want := MCPServer{
		Name:    "deno-server",
		Type:    strPtr("stdio"),
		Command: strPtr("deno"),
		Args:    []string{"run", "server.ts"},
		Env:     map[string]string{"PORT": "3000"},
	}
	if !reflect.DeepEqual(result.YamlConfig, want) {
		t.Fatalf("yamlConfig=%+v want %+v", result.YamlConfig, want)
	}
	if len(result.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", result.Warnings)
	}
}

func TestConvertJsonMcpConfigToYamlMcpConfigSSEAndHTTP(t *testing.T) {
	tests := []struct {
		name       string
		serverName string
		config     McpJsonConfig
		wantConfig MCPServer
	}{
		{
			name:       "converts basic SSE config",
			serverName: "sse-server",
			config:     McpJsonConfig{URL: strPtr("https://api.example.com/sse")},
			wantConfig: MCPServer{Name: "sse-server", URL: strPtr("https://api.example.com/sse")},
		},
		{
			name:       "converts SSE config with type and headers",
			serverName: "sse-auth",
			config: McpJsonConfig{
				Type:    strPtr("sse"),
				URL:     strPtr("https://api.example.com/sse"),
				Headers: map[string]string{"Authorization": "Bearer token", "X-Custom-Header": "value"},
			},
			wantConfig: MCPServer{
				Name: "sse-auth",
				Type: strPtr("sse"),
				URL:  strPtr("https://api.example.com/sse"),
				RequestOptions: &data.RequestOptions{
					Headers: map[string]string{"Authorization": "Bearer token", "X-Custom-Header": "value"},
				},
			},
		},
		{
			name:       "converts HTTP config",
			serverName: "http-server",
			config: McpJsonConfig{
				Type:    strPtr("http"),
				URL:     strPtr("https://api.example.com/http"),
				Headers: map[string]string{"Content-Type": "application/json"},
			},
			wantConfig: MCPServer{
				Name: "http-server",
				Type: strPtr("streamable-http"),
				URL:  strPtr("https://api.example.com/http"),
				RequestOptions: &data.RequestOptions{
					Headers: map[string]string{"Content-Type": "application/json"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ConvertJsonMcpConfigToYamlMcpConfig(tt.serverName, tt.config)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(result.YamlConfig, tt.wantConfig) {
				t.Fatalf("yamlConfig=%+v want %+v", result.YamlConfig, tt.wantConfig)
			}
			if len(result.Warnings) != 0 {
				t.Fatalf("warnings=%v", result.Warnings)
			}
		})
	}
}

func TestConvertJsonMcpConfigToYamlMcpConfigFromParsedHTTPJSON(t *testing.T) {
	parsed := mustParseJSONConfig(t, `{"type":"http","url":"https://test.com/api","headers":{"API-Key":"secret"}}`)
	result, err := ConvertJsonMcpConfigToYamlMcpConfig("parsed-http", parsed)
	if err != nil {
		t.Fatal(err)
	}
	want := MCPServer{
		Name: "parsed-http",
		Type: strPtr("streamable-http"),
		URL:  strPtr("https://test.com/api"),
		RequestOptions: &data.RequestOptions{
			Headers: map[string]string{"API-Key": "secret"},
		},
	}
	if !reflect.DeepEqual(result.YamlConfig, want) {
		t.Fatalf("yamlConfig=%+v want %+v", result.YamlConfig, want)
	}
}

func TestConvertJsonMcpConfigToYamlMcpConfigInvalid(t *testing.T) {
	_, err := ConvertJsonMcpConfigToYamlMcpConfig("invalid", McpJsonConfig{})
	if err == nil || !strings.Contains(err.Error(), "Invalid MCP server configuration") {
		t.Fatalf("err=%v", err)
	}
}

func TestConvertYamlMcpConfigToJsonMcpConfigStdio(t *testing.T) {
	apiKey := testAPIKey()

	tests := []struct {
		name        string
		yamlConfig  MCPServer
		wantName    string
		wantJSON    McpJsonConfig
		wantTimeout *string
		wantWarns   []string
	}{
		{
			name: "converts basic stdio config",
			yamlConfig: MCPServer{
				Name:    "test-server",
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
				Args:    []string{"server.js"},
			},
			wantName: "test-server",
			wantJSON: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
				Args:    []string{"server.js"},
			},
		},
		{
			name: "converts stdio config with env and timeout",
			yamlConfig: MCPServer{
				Name:              "python-server",
				Command:           strPtr("python"),
				Args:              []string{"-m", "server"},
				Env:               map[string]string{"API_KEY": apiKey, "DEBUG": "true"},
				ConnectionTimeout: floatPtr(30000),
			},
			wantName: "python-server",
			wantJSON: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("python"),
				Args:    []string{"-m", "server"},
				Env:     map[string]string{"API_KEY": apiKey, "DEBUG": "true"},
			},
			wantTimeout: strPtr("30000"),
		},
		{
			name: "warns about unsupported cwd field",
			yamlConfig: MCPServer{
				Name:    "cwd-server",
				Command: strPtr("node"),
				Cwd:     strPtr("/path/to/dir"),
			},
			wantName: "cwd-server",
			wantJSON: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
			},
			wantWarns: []string{
				"`cwd` from YAML MCP config not supported in Claude-style JSON, will be removed from server cwd-server",
			},
		},
		{
			name: "warns about unsupported faviconUrl",
			yamlConfig: MCPServer{
				Name:       "icon-server",
				Command:    strPtr("node"),
				FaviconURL: strPtr("https://example.com/icon.png"),
			},
			wantName: "icon-server",
			wantJSON: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("node"),
			},
			wantWarns: []string{
				"`faviconUrl` from YAML MCP config not supported in Claude-style JSON, will be removed from server icon-server",
			},
		},
		{
			name: "converts parsed YAML stdio config",
			yamlConfig: MCPServer{
				Name:    "parsed-stdio",
				Type:    strPtr("stdio"),
				Command: strPtr("bun"),
				Args:    []string{"run", "server.ts"},
				Env:     map[string]string{"NODE_ENV": "production"},
			},
			wantName: "parsed-stdio",
			wantJSON: McpJsonConfig{
				Type:    strPtr("stdio"),
				Command: strPtr("bun"),
				Args:    []string{"run", "server.ts"},
				Env:     map[string]string{"NODE_ENV": "production"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ConvertYamlMcpConfigToJsonMcpConfig(tt.yamlConfig)
			if err != nil {
				t.Fatal(err)
			}
			if result.Name != tt.wantName {
				t.Fatalf("name=%q want %q", result.Name, tt.wantName)
			}
			if !reflect.DeepEqual(result.JSONConfig, tt.wantJSON) {
				t.Fatalf("jsonConfig=%+v want %+v", result.JSONConfig, tt.wantJSON)
			}
			if !reflect.DeepEqual(result.MCPTimeout, tt.wantTimeout) {
				t.Fatalf("MCPTimeout=%v want %v", ptrString(result.MCPTimeout), ptrString(tt.wantTimeout))
			}
			if len(result.Warnings) != len(tt.wantWarns) {
				t.Fatalf("warnings=%v want %v", result.Warnings, tt.wantWarns)
			}
			for i := range tt.wantWarns {
				if result.Warnings[i] != tt.wantWarns[i] {
					t.Fatalf("warning[%d]=%q want %q", i, result.Warnings[i], tt.wantWarns[i])
				}
			}
		})
	}
}

func TestConvertYamlMcpConfigToJsonMcpConfigSSEAndHTTP(t *testing.T) {
	tests := []struct {
		name        string
		yamlConfig  MCPServer
		wantName    string
		wantJSON    McpJsonConfig
		wantTimeout *string
		wantWarns   []string
	}{
		{
			name: "converts basic SSE config",
			yamlConfig: MCPServer{
				Name: "sse-server",
				URL:  strPtr("https://api.example.com/sse"),
			},
			wantName: "sse-server",
			wantJSON: McpJsonConfig{URL: strPtr("https://api.example.com/sse")},
		},
		{
			name: "converts SSE config with type and headers",
			yamlConfig: MCPServer{
				Name: "sse-auth",
				Type: strPtr("sse"),
				URL:  strPtr("https://api.example.com/sse"),
				RequestOptions: &data.RequestOptions{
					Headers: map[string]string{"Authorization": "Bearer token", "X-Custom-Header": "value"},
				},
			},
			wantName: "sse-auth",
			wantJSON: McpJsonConfig{
				Type:    strPtr("sse"),
				URL:     strPtr("https://api.example.com/sse"),
				Headers: map[string]string{"Authorization": "Bearer token", "X-Custom-Header": "value"},
			},
		},
		{
			name: "converts HTTP config",
			yamlConfig: MCPServer{
				Name: "http-server",
				Type: strPtr("streamable-http"),
				URL:  strPtr("https://api.example.com/http"),
				RequestOptions: &data.RequestOptions{
					Headers: map[string]string{"Content-Type": "application/json"},
				},
			},
			wantName: "http-server",
			wantJSON: McpJsonConfig{
				Type:    strPtr("http"),
				URL:     strPtr("https://api.example.com/http"),
				Headers: map[string]string{"Content-Type": "application/json"},
			},
		},
		{
			name: "converts parsed YAML HTTP config",
			yamlConfig: MCPServer{
				Name:              "parsed-http",
				Type:              strPtr("streamable-http"),
				URL:               strPtr("https://test.com/api"),
				RequestOptions:    &data.RequestOptions{Headers: map[string]string{"API-Key": "secret"}},
				ConnectionTimeout: floatPtr(10000),
			},
			wantName: "parsed-http",
			wantJSON: McpJsonConfig{
				Type:    strPtr("http"),
				URL:     strPtr("https://test.com/api"),
				Headers: map[string]string{"API-Key": "secret"},
			},
			wantTimeout: strPtr("10000"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ConvertYamlMcpConfigToJsonMcpConfig(tt.yamlConfig)
			if err != nil {
				t.Fatal(err)
			}
			if result.Name != tt.wantName {
				t.Fatalf("name=%q", result.Name)
			}
			if !reflect.DeepEqual(result.JSONConfig, tt.wantJSON) {
				t.Fatalf("jsonConfig=%+v want %+v", result.JSONConfig, tt.wantJSON)
			}
			if !reflect.DeepEqual(result.MCPTimeout, tt.wantTimeout) {
				t.Fatalf("MCPTimeout=%v want %v", ptrString(result.MCPTimeout), ptrString(tt.wantTimeout))
			}
			if len(result.Warnings) != 0 {
				t.Fatalf("warnings=%v", result.Warnings)
			}
		})
	}
}

func TestConvertYamlMcpConfigToJsonMcpConfigWarnsUnsupportedRequestOptions(t *testing.T) {
	result, err := ConvertYamlMcpConfigToJsonMcpConfig(MCPServer{
		Name: "complex-server",
		URL:  strPtr("https://api.example.com"),
		RequestOptions: &data.RequestOptions{
			Headers:   map[string]string{"API-Key": "secret"},
			Timeout:   floatPtr(5000),
			Proxy:     strPtr("http://proxy.com"),
			VerifySsl: boolPtr(false),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := McpJsonConfig{
		URL:     strPtr("https://api.example.com"),
		Headers: map[string]string{"API-Key": "secret"},
	}
	if !reflect.DeepEqual(result.JSONConfig, wantJSON) {
		t.Fatalf("jsonConfig=%+v want %+v", result.JSONConfig, wantJSON)
	}
	if len(result.Warnings) != 3 {
		t.Fatalf("warnings=%v want 3", result.Warnings)
	}
	wantWarnings := []string{
		"timeout requestOption from YAML MCP config not supported in Claude-style JSON, will be ignored in server complex-server",
		"proxy requestOption from YAML MCP config not supported in Claude-style JSON, will be ignored in server complex-server",
		"verifySsl requestOption from YAML MCP config not supported in Claude-style JSON, will be ignored in server complex-server",
	}
	for _, want := range wantWarnings {
		found := false
		for _, got := range result.Warnings {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("warning %q missing from %v", want, result.Warnings)
		}
	}
}

func TestConvertYamlMcpConfigToJsonMcpConfigInvalid(t *testing.T) {
	_, err := ConvertYamlMcpConfigToJsonMcpConfig(MCPServer{Name: "invalid"})
	if err == nil || !strings.Contains(err.Error(), "Invalid MCP server configuration") {
		t.Fatalf("err=%v", err)
	}
}

func TestConverMcpServersJsonConfigFileToYamlBlocks(t *testing.T) {
	t.Run("converts empty file", func(t *testing.T) {
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(McpServersJsonConfigFile{MCPServers: map[string]McpJsonConfig{}})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 0 || len(result.Warnings) != 0 {
			t.Fatalf("result=%+v", result)
		}
	})

	t.Run("converts file with multiple servers", func(t *testing.T) {
		jsonFile := McpServersJsonConfigFile{MCPServers: map[string]McpJsonConfig{
			"weather-server": {
				Command: strPtr("npx"),
				Args:    []string{"@example/weather-server"},
				Env:     map[string]string{"WEATHER_API_KEY": "key123"},
			},
			"database-server": {
				Type:    strPtr("stdio"),
				Command: strPtr("python"),
				Args:    []string{"-m", "db_server"},
			},
			"api-server": {
				Type:    strPtr("http"),
				URL:     strPtr("https://api.example.com"),
				Headers: map[string]string{"Authorization": "Bearer token"},
			},
			"sse-server": {
				Type: strPtr("sse"),
				URL:  strPtr("https://sse.example.com/stream"),
			},
		}}
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(jsonFile)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 4 || len(result.Warnings) != 0 {
			t.Fatalf("result=%+v", result)
		}
		wantByName := map[string]MCPServer{
			"weather-server": {
				Name:    "weather-server",
				Type:    strPtr("stdio"),
				Command: strPtr("npx"),
				Args:    []string{"@example/weather-server"},
				Env:     map[string]string{"WEATHER_API_KEY": "key123"},
			},
			"database-server": {
				Name:    "database-server",
				Type:    strPtr("stdio"),
				Command: strPtr("python"),
				Args:    []string{"-m", "db_server"},
			},
			"api-server": {
				Name: "api-server",
				Type: strPtr("streamable-http"),
				URL:  strPtr("https://api.example.com"),
				RequestOptions: &data.RequestOptions{
					Headers: map[string]string{"Authorization": "Bearer token"},
				},
			},
			"sse-server": {
				Name: "sse-server",
				Type: strPtr("sse"),
				URL:  strPtr("https://sse.example.com/stream"),
			},
		}
		for _, got := range result.YamlConfigs {
			want, ok := wantByName[got.Name]
			if !ok {
				t.Fatalf("unexpected server %q", got.Name)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("server %s = %+v want %+v", got.Name, got, want)
			}
		}
	})

	t.Run("collects warnings from multiple servers", func(t *testing.T) {
		jsonFile := McpServersJsonConfigFile{MCPServers: map[string]McpJsonConfig{
			"server1": {Command: strPtr("node"), EnvFile: strPtr(".env")},
			"server2": {Command: strPtr("python"), Args: []string{"app.py"}, EnvFile: strPtr(".env.production")},
		}}
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(jsonFile)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 2 || len(result.Warnings) != 2 {
			t.Fatalf("result=%+v", result)
		}
		joined := strings.Join(result.Warnings, "\n")
		if !strings.Contains(joined, "server1") || !strings.Contains(joined, "server2") {
			t.Fatalf("warnings=%v", result.Warnings)
		}
	})

	t.Run("converts parsed JSON file", func(t *testing.T) {
		raw := `{"mcpServers":{"test-stdio":{"command":"node","args":["index.js"]},"test-http":{"type":"http","url":"https://test.com","headers":{"X-Test":"value"}}}}`
		var decoded map[string]any
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			t.Fatal(err)
		}
		parsed, err := ParseClaudeDesktopLikeConfigFile(decoded)
		if err != nil {
			t.Fatal(err)
		}
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(parsed)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 2 {
			t.Fatalf("yamlConfigs=%+v", result.YamlConfigs)
		}
		names := map[string]bool{}
		for _, config := range result.YamlConfigs {
			names[config.Name] = true
		}
		if !names["test-stdio"] || !names["test-http"] {
			t.Fatalf("names=%v", names)
		}
	})

	t.Run("handles mixed valid and problematic configurations", func(t *testing.T) {
		jsonFile := McpServersJsonConfigFile{MCPServers: map[string]McpJsonConfig{
			"good-server": {Command: strPtr("node"), Args: []string{"server.js"}},
			"warning-server": {
				Command: strPtr("python"),
				EnvFile: strPtr(".env"),
				Env:     map[string]string{"PORT": "3000"},
			},
		}}
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(jsonFile)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 2 || len(result.Warnings) != 1 {
			t.Fatalf("result=%+v", result)
		}
		var warningServer *MCPServer
		for i := range result.YamlConfigs {
			if result.YamlConfigs[i].Name == "warning-server" {
				warningServer = &result.YamlConfigs[i]
			}
		}
		if warningServer == nil {
			t.Fatal("warning-server missing")
		}
		if !reflect.DeepEqual(warningServer.Env, map[string]string{"PORT": "3000"}) {
			t.Fatalf("warning-server env=%v", warningServer.Env)
		}
	})

	t.Run("handles environment variable templating in JSON file", func(t *testing.T) {
		jsonFile := McpServersJsonConfigFile{MCPServers: map[string]McpJsonConfig{
			"weather-server": {
				Command: strPtr("npx"),
				Args:    []string{"@example/weather-server"},
				Env: map[string]string{
					"WEATHER_API_KEY": "${WEATHER_API_KEY_ENV_VAR}",
					"STATIC_VALUE":    "production",
					"COMPLEX":         "https://${API_HOST}:${API_PORT}/v1",
				},
			},
		}}
		result, err := ConverMcpServersJsonConfigFileToYamlBlocks(jsonFile)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.YamlConfigs) != 1 {
			t.Fatalf("yamlConfigs=%+v", result.YamlConfigs)
		}
		want := MCPServer{
			Name:    "weather-server",
			Type:    strPtr("stdio"),
			Command: strPtr("npx"),
			Args:    []string{"@example/weather-server"},
			Env: map[string]string{
				"WEATHER_API_KEY": "${{ secrets.WEATHER_API_KEY_ENV_VAR }}",
				"STATIC_VALUE":    "production",
				"COMPLEX":         "https://${{ secrets.API_HOST }}:${{ secrets.API_PORT }}/v1",
			},
		}
		if !reflect.DeepEqual(result.YamlConfigs[0], want) {
			t.Fatalf("yamlConfig=%+v want %+v", result.YamlConfigs[0], want)
		}
	})
}

func TestConvertJsonEnvToYamlEnv(t *testing.T) {
	warnings, _ := ConvertJsonMcpConfigToYamlMcpConfig("test-server", McpJsonConfig{
		Command: strPtr("node"),
		Args:    []string{"server.js"},
		Env: map[string]string{
			"API_KEY": "${WEATHER_API_KEY}",
			"PORT":    "3000",
			"DEBUG":   "${DEBUG_MODE}",
		},
	})
	if len(warnings.Warnings) != 0 {
		t.Fatalf("warnings=%v", warnings.Warnings)
	}
	wantEnv := map[string]string{
		"API_KEY": "${{ secrets.WEATHER_API_KEY }}",
		"PORT":    "3000",
		"DEBUG":   "${{ secrets.DEBUG_MODE }}",
	}
	if !reflect.DeepEqual(warnings.YamlConfig.Env, wantEnv) {
		t.Fatalf("env=%v want %v", warnings.YamlConfig.Env, wantEnv)
	}

	got := ConvertJsonEnvToYamlEnv(map[string]string{
		"CONNECTION_STRING": "postgres://${DB_USER}:${DB_PASS}@${DB_HOST}:5432/mydb",
		"API_URL":           "https://${API_HOST}/v1/${API_VERSION}",
	})
	want := map[string]string{
		"CONNECTION_STRING": "postgres://${{ secrets.DB_USER }}:${{ secrets.DB_PASS }}@${{ secrets.DB_HOST }}:5432/mydb",
		"API_URL":           "https://${{ secrets.API_HOST }}/v1/${{ secrets.API_VERSION }}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertJsonEnvToYamlEnv(map[string]string{
		"STATIC_VALUE": "production",
		"MIXED":        "prefix-${DYNAMIC}-suffix",
		"NUMBER":       "8080",
	})
	want = map[string]string{
		"STATIC_VALUE": "production",
		"MIXED":        "prefix-${{ secrets.DYNAMIC }}-suffix",
		"NUMBER":       "8080",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}
	if ConvertJsonEnvToYamlEnv(nil) != nil {
		t.Fatal("nil env should stay nil")
	}
}

func TestConvertYamlEnvToJsonEnv(t *testing.T) {
	got := ConvertYamlEnvToJsonEnv(map[string]string{
		"API_KEY": "${{ secrets.WEATHER_API_KEY }}",
		"PORT":    "3000",
		"DEBUG":   "${{ secrets.DEBUG_MODE }}",
	})
	want := map[string]string{
		"API_KEY": "${WEATHER_API_KEY}",
		"PORT":    "3000",
		"DEBUG":   "${DEBUG_MODE}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertYamlEnvToJsonEnv(map[string]string{
		"USER_INPUT": "${{ inputs.USER_NAME }}",
		"API_KEY":    "${{ inputs.API_KEY }}",
	})
	want = map[string]string{
		"USER_INPUT": "${USER_NAME}",
		"API_KEY":    "${API_KEY}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertYamlEnvToJsonEnv(map[string]string{
		"SECRET_KEY": "${{ secrets.API_SECRET }}",
		"USER_INPUT": "${{ inputs.USER_NAME }}",
		"MIXED":      "${{ secrets.PART1 }}-${{ inputs.PART2 }}",
	})
	want = map[string]string{
		"SECRET_KEY": "${API_SECRET}",
		"USER_INPUT": "${USER_NAME}",
		"MIXED":      "${PART1}-${PART2}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertYamlEnvToJsonEnv(map[string]string{
		"SPACED":      "${{  secrets.VAR_WITH_SPACES  }}",
		"MIXED_SPACE": "${{ secrets.VAR1 }}-${{inputs.VAR2}}",
	})
	want = map[string]string{
		"SPACED":      "${VAR_WITH_SPACES}",
		"MIXED_SPACE": "${VAR1}-${VAR2}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertYamlEnvToJsonEnv(map[string]string{
		"CONNECTION_STRING": "postgres://${{ secrets.DB_USER }}:${{ secrets.DB_PASS }}@${{ secrets.DB_HOST }}:5432/mydb",
		"API_URL":           "https://${{ inputs.API_HOST }}/v1/${{ secrets.API_VERSION }}",
	})
	want = map[string]string{
		"CONNECTION_STRING": "postgres://${DB_USER}:${DB_PASS}@${DB_HOST}:5432/mydb",
		"API_URL":           "https://${API_HOST}/v1/${API_VERSION}",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}

	got = ConvertYamlEnvToJsonEnv(map[string]string{
		"STATIC_VALUE": "production",
		"MIXED":        "prefix-${{ secrets.DYNAMIC }}-suffix",
		"NUMBER":       "8080",
	})
	want = map[string]string{
		"STATIC_VALUE": "production",
		"MIXED":        "prefix-${DYNAMIC}-suffix",
		"NUMBER":       "8080",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env=%v want %v", got, want)
	}
	if ConvertYamlEnvToJsonEnv(nil) != nil {
		t.Fatal("nil env should stay nil")
	}
}

func TestRoundtripJSONToYAMLToJSON(t *testing.T) {
	originalJSON := McpJsonConfig{
		Command: strPtr("node"),
		Args:    []string{"server.js"},
		Env: map[string]string{
			"API_KEY": "${WEATHER_API_KEY}",
			"STATIC":  "production",
			"COMPLEX": "prefix-${VAR1}-middle-${VAR2}-suffix",
		},
	}
	yamlResult, err := ConvertJsonMcpConfigToYamlMcpConfig("test", originalJSON)
	if err != nil {
		t.Fatal(err)
	}
	jsonResult, err := ConvertYamlMcpConfigToJsonMcpConfig(yamlResult.YamlConfig)
	if err != nil {
		t.Fatal(err)
	}
	want := McpJsonConfig{
		Type:    strPtr("stdio"),
		Command: strPtr("node"),
		Args:    []string{"server.js"},
		Env: map[string]string{
			"API_KEY": "${WEATHER_API_KEY}",
			"STATIC":  "production",
			"COMPLEX": "prefix-${VAR1}-middle-${VAR2}-suffix",
		},
	}
	if !reflect.DeepEqual(jsonResult.JSONConfig, want) {
		t.Fatalf("jsonConfig=%+v want %+v", jsonResult.JSONConfig, want)
	}
}

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func ptrString(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}
