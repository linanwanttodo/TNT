// 编辑后诊断的测试：提取改动路径、格式化诊断、上限与失败容错。
//
// 来源：extensions/cli/src/stream/postEditDiagnostics.test.ts
package stream

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func diagnosticFromJSON(t *testing.T, line int, message string) tools.LSPDiagnostic {
	t.Helper()
	// LSPDiagnostic 的 Range 类型未导出，按 JSON 形状解码构造。
	raw := `{"Range":{"Start":{"Line":` + strconv.Itoa(line) + `,"Character":4}},"Severity":1,"Source":"ts","Message":` +
		mustJSONString(message) + `}`
	var diagnostic tools.LSPDiagnostic
	if err := json.Unmarshal([]byte(raw), &diagnostic); err != nil {
		t.Fatalf("decode diagnostic: %v", err)
	}
	if diagnostic.Range == nil || diagnostic.Range.Start == nil {
		t.Fatalf("diagnostic range did not decode: %+v", diagnostic)
	}
	return diagnostic
}

func mustJSONString(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

type fakeDiagnosticManager struct {
	servers        int
	failStart      bool
	diagnostics    map[string][]tools.LSPDiagnostic
	collectCalls   int
	collectCallsAt []string
}

func (m *fakeDiagnosticManager) EnsureStarted(ctx context.Context, rootPath string, filePath string) (int, error) {
	if m.failStart {
		return 0, context.DeadlineExceeded
	}
	return m.servers, nil
}

func (m *fakeDiagnosticManager) CollectDiagnostics(ctx context.Context, filePath string) ([]tools.LSPDiagnostic, error) {
	m.collectCalls++
	m.collectCallsAt = append(m.collectCallsAt, filePath)
	if m.diagnostics == nil {
		return nil, nil
	}
	return m.diagnostics[filePath], nil
}

func stringSlicesEqual(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestEditedPaths(t *testing.T) {
	t.Run("reads the path each file-changing tool names", func(t *testing.T) {
		if got := corestream.EditedPaths("Write", map[string]any{"filepath": "src/a.ts"}); !stringSlicesEqual(got, []string{"src/a.ts"}) {
			t.Fatalf("Write paths = %v", got)
		}
		if got := corestream.EditedPaths("Edit", map[string]any{"file_path": "src/b.ts"}); !stringSlicesEqual(got, []string{"src/b.ts"}) {
			t.Fatalf("Edit paths = %v", got)
		}
		if got := corestream.EditedPaths("MultiEdit", map[string]any{"file_path": "src/c.ts"}); !stringSlicesEqual(got, []string{"src/c.ts"}) {
			t.Fatalf("MultiEdit paths = %v", got)
		}
	})

	t.Run("reads every path a patch names, once", func(t *testing.T) {
		patch := strings.Join([]string{
			"*** Begin Patch",
			"*** Update File: src/a.ts",
			"+a",
			"*** Update File: src/b.ts",
			"+b",
			"*** End Patch",
		}, "\n")
		got := corestream.EditedPaths("ApplyPatch", map[string]any{"patch": patch})
		if !stringSlicesEqual(got, []string{"src/a.ts", "src/b.ts"}) {
			t.Fatalf("ApplyPatch paths = %v", got)
		}
	})

	t.Run("returns nothing for a tool that does not change files", func(t *testing.T) {
		cases := []struct {
			name string
			args map[string]any
		}{
			{"Read", map[string]any{"filepath": "src/a.ts"}},
			{"Bash", map[string]any{"command": "ls"}},
			{"Edit", nil},
			{"ApplyPatch", map[string]any{"patch": "not a patch"}},
		}
		for _, tc := range cases {
			if got := corestream.EditedPaths(tc.name, tc.args); len(got) != 0 {
				t.Fatalf("%s(%v) = %v, want empty", tc.name, tc.args, got)
			}
		}
	})
}

func TestCollectPostEditDiagnostics(t *testing.T) {
	t.Run("says nothing when no language server is configured", func(t *testing.T) {
		fake := &fakeDiagnosticManager{servers: 0}
		if got := corestream.CollectPostEditDiagnostics(context.Background(), []string{"src/a.ts"}, fake, "/workspace"); got != nil {
			t.Fatalf("diagnostics = %q, want nil", *got)
		}
		if fake.collectCalls != 0 {
			t.Fatalf("collectDiagnostics called %d times, want 0", fake.collectCalls)
		}
	})

	t.Run("formats the diagnostics a server published", func(t *testing.T) {
		file := filepath.Join("/workspace", "src/a.ts")
		fake := &fakeDiagnosticManager{
			servers:     1,
			diagnostics: map[string][]tools.LSPDiagnostic{file: {diagnosticFromJSON(t, 2, "Type error")}},
		}
		text := corestream.CollectPostEditDiagnostics(context.Background(), []string{"src/a.ts"}, fake, "/workspace")
		if text == nil {
			t.Fatalf("diagnostics = nil, want text")
		}
		if !strings.Contains(*text, "Diagnostics after this edit (1):") {
			t.Fatalf("text = %q, want header", *text)
		}
		if !strings.Contains(*text, "src/a.ts:3:5 error [ts]: Type error") {
			t.Fatalf("text = %q, want formatted diagnostic", *text)
		}
	})

	t.Run("says nothing when the files are clean", func(t *testing.T) {
		fake := &fakeDiagnosticManager{servers: 1}
		if got := corestream.CollectPostEditDiagnostics(context.Background(), []string{"src/a.ts"}, fake, "/workspace"); got != nil {
			t.Fatalf("diagnostics = %q, want nil", *got)
		}
	})

	t.Run("does not let a broken server fail the edit", func(t *testing.T) {
		fake := &fakeDiagnosticManager{failStart: true}
		if got := corestream.CollectPostEditDiagnostics(context.Background(), []string{"src/a.ts"}, fake, "/workspace"); got != nil {
			t.Fatalf("diagnostics = %q, want nil", *got)
		}
	})

	t.Run("checks at most three files", func(t *testing.T) {
		fake := &fakeDiagnosticManager{servers: 1}
		paths := []string{"src/a.ts", "src/b.ts", "src/c.ts", "src/d.ts"}
		corestream.CollectPostEditDiagnostics(context.Background(), paths, fake, "/workspace")
		if fake.collectCalls != 3 {
			t.Fatalf("collectDiagnostics called %d times, want 3", fake.collectCalls)
		}
	})

	t.Run("caps the number of lines it returns", func(t *testing.T) {
		file := filepath.Join("/workspace", "src/a.ts")
		many := make([]tools.LSPDiagnostic, 0, 30)
		for index := 0; index < 30; index++ {
			many = append(many, diagnosticFromJSON(t, index, "problem "+strconv.Itoa(index)))
		}
		fake := &fakeDiagnosticManager{
			servers:     1,
			diagnostics: map[string][]tools.LSPDiagnostic{file: many},
		}
		text := corestream.CollectPostEditDiagnostics(context.Background(), []string{"src/a.ts"}, fake, "/workspace")
		if text == nil {
			t.Fatalf("diagnostics = nil, want text")
		}
		if got := strings.Count(*text, "src/a.ts:"); got != 20 {
			t.Fatalf("diagnostic lines = %d, want 20", got)
		}
	})
}

func TestPostEditDiagnostics(t *testing.T) {
	t.Run("does not start a server for a tool that changes no file", func(t *testing.T) {
		if got := corestream.PostEditDiagnostics(context.Background(), "Read", map[string]any{"filepath": "a.ts"}); got != nil {
			t.Fatalf("diagnostics = %q, want nil", *got)
		}
	})
}
