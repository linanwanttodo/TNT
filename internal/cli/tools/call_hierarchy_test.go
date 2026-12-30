// 文件用途：CallHierarchy 工具测试（入向/出向调用点），并承载同批 LSP 工具测试共用的
// 最小假 LSP 服务器（stdio JSON-RPC）与插件夹具。
//
// 来源：extensions/cli/src/tools/callHierarchy.test.ts
package tools_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/lsp"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// t247LspSetup 创建插件目录与工作目录，并把 TNT_PLUGINS_DIR 指向临时插件树。
func t247LspSetup(t *testing.T) (string, string) {
	t.Helper()
	pluginsDir := t.TempDir()
	workDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Cleanup(func() {
		_ = lsp.DisposeLspManager("")
		_ = lsp.DisposeLspManager(workDir)
	})
	return pluginsDir, workDir
}

// t247WriteLspPlugin 写出一个声明假 LSP 服务器的插件清单。
func t247WriteLspPlugin(t *testing.T, pluginsDir string) {
	t.Helper()
	root := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"name": "voice",
		"lspServers": map[string]any{
			"fake": map[string]any{
				"command": os.Args[0],
				"args":    []any{"-test.run=^TestT247FakeLspServerProcess$"},
				"env":     map[string]any{"TNT_FAKE_LSP_SERVER": "1"},
			},
		},
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

// t247WriteLspFile 在 workDir 写下样例文件并返回绝对路径。
func t247WriteLspFile(t *testing.T, workDir, name, content string) string {
	t.Helper()
	target := filepath.Join(workDir, name)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return target
}

func t247RunTool(t *testing.T, tool *tools.Tool, args map[string]any) string {
	t.Helper()
	result, err := tool.Run(args, &tools.ToolRunContext{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return tools.ToolResultContent(result)
}

// TestT247FakeLspServerProcess 只在被当作假语言服务器启动时运行。
func TestT247FakeLspServerProcess(t *testing.T) {
	if os.Getenv("TNT_FAKE_LSP_SERVER") != "1" {
		return
	}
	t247FakeLspServe()
	os.Exit(0)
}

func t247FakeLspSend(payload any) {
	body, _ := json.Marshal(payload)
	fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

func t247FakeLspRespond(id any, result any) {
	t247FakeLspSend(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func t247FakeLspHandle(message map[string]any) {
	id, hasID := message["id"]
	method, _ := message["method"].(string)
	if !hasID {
		switch method {
		case "textDocument/didOpen", "textDocument/didChange":
			params, _ := message["params"].(map[string]any)
			doc, _ := params["textDocument"].(map[string]any)
			uri, _ := doc["uri"].(string)
			text, _ := doc["text"].(string)
			if method == "textDocument/didChange" {
				changes, _ := params["contentChanges"].([]any)
				if len(changes) > 0 {
					if change, ok := changes[0].(map[string]any); ok {
						text, _ = change["text"].(string)
					}
				}
			}
			diagnostics := []any{}
			if strings.Contains(text, "BAD") {
				diagnostics = append(diagnostics, map[string]any{
					"range": map[string]any{
						"start": map[string]any{"line": 0, "character": 0},
						"end":   map[string]any{"line": 0, "character": 1},
					},
					"severity": 1,
					"source":   "fake-lsp",
					"message":  "fake diagnostic for " + uri,
				})
			}
			t247FakeLspSend(map[string]any{
				"jsonrpc": "2.0",
				"method":  "textDocument/publishDiagnostics",
				"params":  map[string]any{"uri": uri, "diagnostics": diagnostics},
			})
		case "exit":
			os.Exit(0)
		}
		return
	}
	params, _ := message["params"].(map[string]any)
	position, _ := params["position"].(map[string]any)
	switch method {
	case "initialize":
		t247FakeLspRespond(id, map[string]any{
			"capabilities": map[string]any{"textDocumentSync": 1},
			"serverInfo":   map[string]any{"name": "fake-lsp", "version": "1.0.0"},
		})
	case "shutdown":
		t247FakeLspRespond(id, nil)
	case "textDocument/hover":
		t247FakeLspRespond(id, map[string]any{
			"contents": fmt.Sprintf("hover at %v:%v", position["line"], position["character"]),
		})
	case "textDocument/completion":
		t247FakeLspRespond(id, map[string]any{
			"isIncomplete": false,
			"items": []any{
				map[string]any{"label": fmt.Sprintf("candidate at %v:%v", position["line"], position["character"]), "kind": 2, "detail": "fake signature"},
				map[string]any{"label": "secondCandidate", "kind": 6},
				map[string]any{"label": "thirdCandidate", "kind": 3},
			},
		})
	case "textDocument/definition":
		t247FakeLspRespond(id, []any{map[string]any{
			"uri": "file:///workspace/src/def.ts",
			"range": map[string]any{
				"start": map[string]any{"line": 1, "character": 2},
				"end":   map[string]any{"line": 1, "character": 8},
			},
		}})
	case "textDocument/implementation":
		t247FakeLspRespond(id, []any{map[string]any{
			"uri": "file:///workspace/src/impl.ts",
			"range": map[string]any{
				"start": map[string]any{"line": 3, "character": 4},
				"end":   map[string]any{"line": 3, "character": 10},
			},
		}})
	case "textDocument/references":
		endLine := 0
		if value, ok := position["line"].(float64); ok {
			endLine = int(value)
		}
		t247FakeLspRespond(id, []any{
			map[string]any{
				"uri": "file:///workspace/src/decl.ts",
				"range": map[string]any{
					"start": map[string]any{"line": 1, "character": 4},
					"end":   map[string]any{"line": 1, "character": endLine},
				},
			},
			map[string]any{
				"uri": "file:///workspace/src/use.ts",
				"range": map[string]any{
					"start": map[string]any{"line": 6, "character": 2},
					"end":   map[string]any{"line": 6, "character": 8},
				},
			},
		})
	case "textDocument/prepareCallHierarchy":
		t247FakeLspRespond(id, []any{map[string]any{
			"name": "knownSymbol",
			"kind": 12,
			"uri":  "file:///workspace/src/known.ts",
			"range": map[string]any{
				"start": map[string]any{"line": 4, "character": 2},
				"end":   map[string]any{"line": 4, "character": 14},
			},
			"selectionRange": map[string]any{
				"start": map[string]any{"line": 4, "character": 2},
				"end":   map[string]any{"line": 4, "character": 14},
			},
		}})
	case "callHierarchy/incomingCalls":
		t247FakeLspRespond(id, []any{map[string]any{
			"from": map[string]any{
				"name": "callerFn",
				"kind": 12,
				"uri":  "file:///workspace/src/caller.ts",
				"range": map[string]any{
					"start": map[string]any{"line": 2, "character": 0},
					"end":   map[string]any{"line": 2, "character": 20},
				},
				"selectionRange": map[string]any{
					"start": map[string]any{"line": 2, "character": 4},
					"end":   map[string]any{"line": 2, "character": 12},
				},
			},
			"fromRanges": []any{map[string]any{
				"start": map[string]any{"line": 2, "character": 4},
				"end":   map[string]any{"line": 2, "character": 10},
			}},
		}})
	case "callHierarchy/outgoingCalls":
		t247FakeLspRespond(id, []any{map[string]any{
			"to": map[string]any{
				"name": "calleeFn",
				"kind": 12,
				"uri":  "file:///workspace/src/callee.ts",
				"range": map[string]any{
					"start": map[string]any{"line": 7, "character": 2},
					"end":   map[string]any{"line": 7, "character": 12},
				},
				"selectionRange": map[string]any{
					"start": map[string]any{"line": 7, "character": 2},
					"end":   map[string]any{"line": 7, "character": 12},
				},
			},
			"fromRanges": []any{map[string]any{
				"start": map[string]any{"line": 4, "character": 6},
				"end":   map[string]any{"line": 4, "character": 12},
			}},
		}})
	case "textDocument/documentSymbol":
		t247FakeLspRespond(id, []any{map[string]any{
			"name": "Greeter",
			"kind": 5,
			"range": map[string]any{
				"start": map[string]any{"line": 0, "character": 0},
				"end":   map[string]any{"line": 3, "character": 1},
			},
			"selectionRange": map[string]any{
				"start": map[string]any{"line": 0, "character": 6},
				"end":   map[string]any{"line": 0, "character": 13},
			},
			"children": []any{map[string]any{
				"name": "greet",
				"kind": 6,
				"range": map[string]any{
					"start": map[string]any{"line": 1, "character": 2},
					"end":   map[string]any{"line": 2, "character": 3},
				},
				"selectionRange": map[string]any{
					"start": map[string]any{"line": 1, "character": 2},
					"end":   map[string]any{"line": 1, "character": 7},
				},
				"children": []any{},
			}},
		}})
	case "workspace/symbol":
		query, _ := params["query"].(string)
		if strings.HasPrefix(query, "known") {
			t247FakeLspRespond(id, []any{map[string]any{
				"name": "knownSymbol",
				"kind": 12,
				"location": map[string]any{
					"uri": "file:///workspace/src/known.ts",
					"range": map[string]any{
						"start": map[string]any{"line": 4, "character": 2},
						"end":   map[string]any{"line": 4, "character": 14},
					},
				},
			}})
			return
		}
		t247FakeLspRespond(id, []any{})
	case "test/slow":
		// 永不回答，供客户端超时路径使用。
	default:
		t247FakeLspSend(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"error":   map[string]any{"code": -32601, "message": "Unknown method " + method},
		})
	}
}

func t247FakeLspServe() {
	reader := bufio.NewReader(os.Stdin)
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				if err != io.EOF {
					return
				}
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				value := strings.TrimSpace(line[len("content-length:"):])
				if parsed, err := strconv.Atoi(value); err == nil {
					length = parsed
				}
			}
		}
		if length < 0 {
			continue
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			return
		}
		var message map[string]any
		if err := json.Unmarshal(body, &message); err != nil {
			continue
		}
		t247FakeLspHandle(message)
	}
}

func TestT247CallHierarchyTool(t *testing.T) {
	tool := tools.CallHierarchyTool

	position := func(t *testing.T, workDir, direction string) map[string]any {
		return map[string]any{
			"file_path": t247WriteLspFile(t, workDir, "sample.ts", "const value = 1\n"),
			"line":      float64(5),
			"character": float64(3),
			"direction": direction,
		}
	}

	t.Run("is read-only and needs a position and direction", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("CallHierarchy should be read-only and built in")
		}
		want := []string{"file_path", "line", "character", "direction"}
		if len(tool.Parameters.Required) != len(want) {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
		for i, name := range want {
			if tool.Parameters.Required[i] != name {
				t.Fatalf("required = %v, want %v", tool.Parameters.Required, want)
			}
		}
	})

	t.Run("rejects a direction the protocol does not have", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		args := position(t, workDir, "sideways")
		if result := t247RunTool(t, tool, args); !strings.Contains(result, `"incoming" or "outgoing"`) {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		if result := t247RunTool(t, tool, position(t, workDir, "incoming")); !strings.Contains(result, "No language server is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("lists the callers of a symbol", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, position(t, workDir, "incoming"))
		for _, want := range []string{"knownSymbol (incoming)", "callerFn", "caller.ts:3:5"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
		if strings.Contains(result, "file:///workspace") {
			t.Fatalf("result leaked a file URI: %q", result)
		}
	})

	t.Run("lists what a symbol calls", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, position(t, workDir, "outgoing"))
		for _, want := range []string{"knownSymbol (outgoing)", "calleeFn", "callee.ts:8:3"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("reports a missing file", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		args := position(t, workDir, "incoming")
		args["file_path"] = filepath.Join(workDir, "absent.ts")
		if result := t247RunTool(t, tool, args); !strings.Contains(result, "No such file") {
			t.Fatalf("result = %q", result)
		}
	})
}

func filepathJoin(dir, name string) string { return filepath.Join(dir, name) }
