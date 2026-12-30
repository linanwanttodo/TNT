// 自动补全过滤测试辅助：把用例输入写入临时文件，跑真实 CompletionProvider 并比较补全结果。
//
// 来源：core/autocomplete/filtering/test/util.ts
package test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const fimDelimiter = "<|fim|>"

func parseFimExample(text string) (prefix, suffix string) {
	parts := strings.SplitN(text, fimDelimiter, 2)
	prefix = parts[0]
	if len(parts) > 1 {
		suffix = parts[1]
	}
	return prefix, suffix
}

var (
	testFixturesOnce sync.Once
	sharedTestIde    *util.FileSystemIde
	sharedConfig     *config.ConfigHandler
)

func testFixtures() (*util.FileSystemIde, *config.ConfigHandler) {
	testFixturesOnce.Do(func() {
		sharedTestIde = util.NewFileSystemIde(coretest.TestDirURI, "vscode")
		sharedConfig = config.NewConfigHandler(sharedTestIde, &llm.LLMLogger{})
	})
	return sharedTestIde, sharedConfig
}

// TestAutocompleteFiltering 运行一条过滤测试用例并校验与期望补全一致。
func TestAutocompleteFiltering(t *testing.T, testCase AutocompleteFilteringTestInput) {
	t.Helper()

	prefix, _ := parseFimExample(testCase.Input)

	mockLLM := llms.NewMockLLM(core.LLMOptions{Model: "mock"})
	mockLLM.Completion = testCase.LLMOutput

	ide, configHandler := testFixtures()
	workspaceDirs, err := ide.GetWorkspaceDirs(context.Background())
	if err != nil || len(workspaceDirs) == 0 {
		t.Fatalf("test ide has no workspace dir: %v", err)
	}
	fileURI := util.JoinPathsToURI(workspaceDirs[0], testCase.Filename)
	if err := ide.WriteFile(context.Background(), fileURI, strings.Replace(testCase.Input, fimDelimiter, "", 1)); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	provider := autocomplete.NewCompletionProvider(
		configHandler,
		ide,
		func(ctx context.Context) (core.ILLM, error) { return mockLLM, nil },
		func(e error) {},
		func(ctx context.Context, filepath, contents string, cursorIndex int, ide core.IDE, lang util.LanguageInfo) ([]autocompleteutil.AutocompleteCodeSnippet, error) {
			return nil, nil
		},
		nil,
	)

	prefixLines := strings.Split(prefix, "\n")
	line := len(prefixLines) - 1
	character := len([]rune(prefixLines[line]))
	autocompleteInput := autocompleteutil.AutocompleteInput{
		IsUntitledFile:        false,
		CompletionID:          "test-completion-id",
		Filepath:              fileURI,
		Pos:                   core.Position{Line: line, Character: character},
		RecentlyEditedRanges:  []autocompleteutil.RecentlyEditedRange{},
		RecentlyVisitedRanges: []autocompleteutil.AutocompleteCodeSnippet{},
	}

	result := provider.ProvideInlineCompletionItems(nil, autocompleteInput, false)

	if testCase.ExpectedCompletion == nil {
		if result != nil {
			t.Fatalf("expected no completion, got %q", result.Completion)
		}
		return
	}
	if result == nil {
		t.Fatalf("expected completion %q, got nil", *testCase.ExpectedCompletion)
	}
	if result.Completion != *testCase.ExpectedCompletion {
		t.Fatalf("completion mismatch:\ngot:  %q\nwant: %q", result.Completion, *testCase.ExpectedCompletion)
	}
}
