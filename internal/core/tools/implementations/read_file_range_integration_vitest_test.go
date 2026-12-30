// readFileRange 集成测试：越界范围、行号校验与正常范围读取。
// 来源：core/tools/implementations/readFileRange.integration.vitest.ts
package implementations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// stubIDE 只实现测试用到的方法，其余方法由嵌入的接口提供（调用即 panic）。
type stubIDE struct {
	core.IDE
	workspaceDirs  []string
	ideInfo        core.IdeInfo
	readRange      func(ctx context.Context, uri string, rng core.Range) (string, error)
	readRangeCalls []core.Range
	readRangeURIs  []string
	exists         bool
	runCommands    []string
	diffs          []string
}

func (s *stubIDE) GetWorkspaceDirs(_ context.Context) ([]string, error) {
	return s.workspaceDirs, nil
}

func (s *stubIDE) ReadRangeInFile(ctx context.Context, uri string, rng core.Range) (string, error) {
	s.readRangeURIs = append(s.readRangeURIs, uri)
	s.readRangeCalls = append(s.readRangeCalls, rng)
	if s.readRange != nil {
		return s.readRange(ctx, uri, rng)
	}
	return "", nil
}

func (s *stubIDE) GetIdeInfo(_ context.Context) (core.IdeInfo, error) {
	return s.ideInfo, nil
}

func (s *stubIDE) FileExists(_ context.Context, _ string) (bool, error) {
	return s.exists, nil
}

func (s *stubIDE) RunCommand(_ context.Context, command string, _ *core.TerminalOptions) error {
	s.runCommands = append(s.runCommands, command)
	return nil
}

func (s *stubIDE) GetDiff(_ context.Context, _ bool) ([]string, error) {
	return s.diffs, nil
}

func writeTempTestFile(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadFileRangeImplHandlesOutOfBoundsRangesGracefully(t *testing.T) {
	path := writeTempTestFile(t, "test.txt")
	ctx := context.Background()

	// 用例 1：起始行超出文件末尾，IDE 返回空串。
	ide1 := &stubIDE{
		workspaceDirs: []string{"file:///workspace"},
		readRange: func(context.Context, string, core.Range) (string, error) {
			return "", nil
		},
	}
	extras1 := core.ToolExtras{IDE: ide1, Config: core.TntConfig{}}
	result1, err := ReadFileRangeImpl(ctx, map[string]any{
		"filepath":  path,
		"startLine": float64(100),
		"endLine":   float64(105),
	}, extras1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result1) != 1 {
		t.Fatalf("result length = %d, want 1", len(result1))
	}
	if result1[0].Content != "" {
		t.Errorf("content = %q, want empty", result1[0].Content)
	}
	wantDesc1 := fmt.Sprintf("%s (lines 100-105)", path)
	if result1[0].Description != wantDesc1 {
		t.Errorf("description = %q, want %q", result1[0].Description, wantDesc1)
	}

	// 用例 2：结束行超出文件末尾，IDE 返回可用内容。
	ide2 := &stubIDE{
		workspaceDirs: []string{"file:///workspace"},
		readRange: func(context.Context, string, core.Range) (string, error) {
			return "line5\nline6", nil
		},
	}
	extras2 := core.ToolExtras{IDE: ide2, Config: core.TntConfig{}}
	result2, err := ReadFileRangeImpl(ctx, map[string]any{
		"filepath":  path,
		"startLine": float64(5),
		"endLine":   float64(100),
	}, extras2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result2[0].Content != "line5\nline6" {
		t.Errorf("content = %q, want %q", result2[0].Content, "line5\nline6")
	}
	wantDesc2 := fmt.Sprintf("%s (lines 5-100)", path)
	if result2[0].Description != wantDesc2 {
		t.Errorf("description = %q, want %q", result2[0].Description, wantDesc2)
	}

	// IDE 收到的是 0-based 范围。
	wantRange1 := core.Range{
		Start: core.Position{Line: 99, Character: 0},
		End:   core.Position{Line: 104, Character: MaxCharPosition},
	}
	if len(ide1.readRangeCalls) != 1 || ide1.readRangeCalls[0] != wantRange1 {
		t.Errorf("ide1 range calls = %+v, want [%+v]", ide1.readRangeCalls, wantRange1)
	}
	wantRange2 := core.Range{
		Start: core.Position{Line: 4, Character: 0},
		End:   core.Position{Line: 99, Character: MaxCharPosition},
	}
	if len(ide2.readRangeCalls) != 1 || ide2.readRangeCalls[0] != wantRange2 {
		t.Errorf("ide2 range calls = %+v, want [%+v]", ide2.readRangeCalls, wantRange2)
	}
	wantURI := util.LocalPathToUri(path)
	if ide1.readRangeURIs[0] != wantURI {
		t.Errorf("ide1 uri = %q, want %q", ide1.readRangeURIs[0], wantURI)
	}
}

func TestReadFileRangeImplValidatesLineNumberConstraints(t *testing.T) {
	ctx := context.Background()
	extras := core.ToolExtras{IDE: &stubIDE{}, Config: core.TntConfig{}}

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "startLine zero",
			args: map[string]any{"filepath": "test.txt", "startLine": float64(0), "endLine": float64(5)},
			want: "startLine must be 1 or greater",
		},
		{
			name: "negative startLine",
			args: map[string]any{"filepath": "test.txt", "startLine": float64(-1), "endLine": float64(5)},
			want: "Negative line numbers are not supported",
		},
		{
			name: "endLine zero",
			args: map[string]any{"filepath": "test.txt", "startLine": float64(1), "endLine": float64(0)},
			want: "endLine must be 1 or greater",
		},
		{
			name: "negative endLine",
			args: map[string]any{"filepath": "test.txt", "startLine": float64(1), "endLine": float64(-1)},
			want: "Negative line numbers are not supported",
		},
		{
			name: "endLine before startLine",
			args: map[string]any{"filepath": "test.txt", "startLine": float64(10), "endLine": float64(5)},
			want: "endLine (5) must be greater than or equal to startLine (10)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadFileRangeImpl(ctx, tc.args, extras)
			if err == nil {
				t.Fatalf("expected error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestReadFileRangeImplHandlesNormalRangesCorrectly(t *testing.T) {
	path := writeTempTestFile(t, "test.txt")
	ctx := context.Background()
	ide := &stubIDE{
		workspaceDirs: []string{"file:///workspace"},
		readRange: func(context.Context, string, core.Range) (string, error) {
			return "line2\nline3\nline4", nil
		},
	}
	extras := core.ToolExtras{IDE: ide, Config: core.TntConfig{}}

	result, err := ReadFileRangeImpl(ctx, map[string]any{
		"filepath":  path,
		"startLine": float64(2),
		"endLine":   float64(4),
	}, extras)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("result length = %d, want 1", len(result))
	}
	want := core.ContextItem{
		Name:        "test.txt",
		Description: fmt.Sprintf("%s (lines 2-4)", path),
		Content:     "line2\nline3\nline4",
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: util.LocalPathToUri(path),
		},
	}
	if result[0].Name != want.Name || result[0].Description != want.Description ||
		result[0].Content != want.Content || result[0].URI == nil ||
		result[0].URI.Type != want.URI.Type || result[0].URI.Value != want.URI.Value {
		t.Errorf("result = %+v, want %+v", result[0], want)
	}

	wantRange := core.Range{
		Start: core.Position{Line: 1, Character: 0},
		End:   core.Position{Line: 3, Character: MaxCharPosition},
	}
	if len(ide.readRangeCalls) != 1 || ide.readRangeCalls[0] != wantRange {
		t.Errorf("range calls = %+v, want [%+v]", ide.readRangeCalls, wantRange)
	}
}
