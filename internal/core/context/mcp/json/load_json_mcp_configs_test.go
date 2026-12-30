// JSON MCP 配置加载自检：JSONC 注释剥离、Claude Desktop 风格文件转换、去重。
//
// 来源：core/context/mcp/json/loadJsonMcpConfigs.ts
package json

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type jsonLoaderFakeIDE struct {
	core.IDE
	workspaceDirs []string
	exists        map[string]bool
}

func (f *jsonLoaderFakeIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return f.workspaceDirs, nil
}

func (f *jsonLoaderFakeIDE) FileExists(ctx context.Context, fileURI string) (bool, error) {
	if f.exists != nil {
		return f.exists[fileURI], nil
	}
	return true, nil
}

func (f *jsonLoaderFakeIDE) ReadFile(ctx context.Context, fileURI string) (string, error) {
	content, err := os.ReadFile(util.LocalPathOrUriToPath(fileURI))
	return string(content), err
}

func TestLoadJSONMcpConfigsParsesClaudeDesktopFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".tnt", "mcpServers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{
		// 注释和尾随逗号都应被兼容
		"mcpServers": {
			"filesystem": {
				"command": "npx",
				"args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
			},
		},
	}`
	if err := os.WriteFile(filepath.Join(dir, "servers.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ide := &jsonLoaderFakeIDE{workspaceDirs: []string{util.LocalPathToUri(root)}}
	servers, errs, err := LoadJsonMcpConfigs(context.Background(), ide, false, nil)
	if err != nil {
		t.Fatalf("LoadJsonMcpConfigs: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	if len(servers) != 1 {
		t.Fatalf("servers = %d, want 1", len(servers))
	}
	if servers[0].ID != "filesystem" || servers[0].Command != "npx" || len(servers[0].Args) != 3 {
		t.Fatalf("server = %+v", servers[0])
	}
}

func TestStripJSONCommentsKeepsStrings(t *testing.T) {
	input := `{"url": "https://example.com/a//b", // trailing comment
	"n": 1,}`
	stripped := stripJSONComments(input)
	if stripped != "{\"url\": \"https://example.com/a//b\", \n\t\"n\": 1}" {
		t.Fatalf("stripped = %q", stripped)
	}
}
