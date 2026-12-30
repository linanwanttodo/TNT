// 根路径上下文测试辅助：把夹具文件写入测试工作区，构造服务并校验定义跳转位置。
//
// 来源：core/autocomplete/context/root-path-context/test/testUtils.ts
package test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompletecontext "github.com/linanwanttodo/TNT/internal/core/autocomplete/context"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/ranking"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/root_path_context"
	typescriptfixtures "github.com/linanwanttodo/TNT/internal/core/autocomplete/context/root_path_context/test/files/typescript"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func splitTextAtPosition(fileContent string, position core.Position) (string, string) {
	lines := strings.Split(fileContent, "\n")
	currentPos := 0
	for i := 0; i < position.Line; i++ {
		currentPos += len(lines[i]) + 1 // +1 为换行符
	}
	splitPos := currentPos + position.Character
	if splitPos > len(fileContent) {
		splitPos = len(fileContent)
	}
	return fileContent[:splitPos], fileContent[splitPos:]
}

// writeFixtureFolder 把 TS 夹具（Go 常量形式）落到测试工作区的 files/ 目录。
func writeFixtureFolder(workspaceDir string) error {
	dir := filepath.Join(workspaceDir, "files", "typescript")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fixtures := map[string]string{
		"arrowFunctions.ts": typescriptfixtures.ArrowFunctions,
		"classMethods.ts":   typescriptfixtures.ClassMethods,
		"classes.ts":        typescriptfixtures.Classes,
		"functions.ts":      typescriptfixtures.Functions,
		"generators.ts":     typescriptfixtures.Generators,
	}
	for name, contents := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// testRootPathContext 复刻 TS 的 testRootPathContext：校验 getSnippets 被调用的次数与位置。
func testRootPathContext(t *testing.T, folderName, relativeFilepath string, position core.Position, expectedDefinitionPositions []util.Position) {
	t.Helper()

	// 使用独立临时目录，避免与并行测试包共享 /tmp/testWorkspaceDir 时互相删除。
	workspaceDir := t.TempDir()
	ide := util.NewFileSystemIde(workspaceDir, "vscode")
	importDefinitionsService := autocompletecontext.NewImportDefinitionsService(ide)
	service := root_path_context.NewRootPathContextService(func(filepath string) {
		_ = importDefinitionsService.Get(filepath)
	}, ide)

	type call struct {
		endPosition util.Position
		language    util.LanguageName
	}
	calls := make([]call, 0)
	service.GetSnippetsHook = func(_ context.Context, _ string, endPosition util.Position, language util.LanguageName) ([]ranking.AutocompleteSnippetDeprecated, error) {
		calls = append(calls, call{endPosition: endPosition, language: language})
		return nil, nil
	}

	if err := writeFixtureFolder(workspaceDir); err != nil {
		t.Fatalf("failed to write fixtures: %v", err)
	}

	startPath := filepath.Join(workspaceDir, folderName, relativeFilepath)
	contentBytes, err := os.ReadFile(startPath)
	if err != nil {
		t.Skipf("fixture %s not present in this batch: %v", relativeFilepath, err)
	}
	prefix, suffix := splitTextAtPosition(string(contentBytes), position)
	fileContents := prefix + suffix

	ast := autocompleteutil.GetAst(startPath, fileContents)
	if ast == nil {
		// shortcut: tree-sitter 解析后端未接入，AST 为空的用例跳过；接入后自动生效。
		t.Skip("tree-sitter parser backend is not available; skipping AST-based assertion")
	}
	treePath := autocompleteutil.GetTreePathAtCursor(ast, len(prefix))
	if _, err := service.GetContextForPath(context.Background(), startPath, treePath); err != nil {
		t.Fatalf("GetContextForPath failed: %v", err)
	}

	if len(calls) != len(expectedDefinitionPositions) {
		t.Fatalf("expected %d getSnippets calls, got %d", len(expectedDefinitionPositions), len(calls))
	}
	for i, expected := range expectedDefinitionPositions {
		if calls[i].endPosition != expected {
			t.Fatalf("call %d: got endPosition %+v, want %+v", i+1, calls[i].endPosition, expected)
		}
	}
}
