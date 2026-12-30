// 就近 rules.md 加载测试。
//
// 来源：core/config/markdown/loadCodebaseRules.vitest.ts
package markdown

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type codebaseMockIDE struct {
	core.IDE
	readFile func(uri string) (string, error)
}

func (m *codebaseMockIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"file:///workspace"}, nil
}

func (m *codebaseMockIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	return m.readFile(uri)
}

var codebaseRuleContent = map[string]string{
	"file:///workspace/src/rules.md":            "# General Rules\nFollow coding standards",
	"file:///workspace/src/redux/rules.md":      "---\nglobs: \"**/*.{ts,tsx}\"\n---\n# Redux Rules\nUse Redux Toolkit",
	"file:///workspace/src/components/rules.md": "---\nglobs: [\"**/*.tsx\", \"**/*.jsx\"]\n---\n# Component Rules\nUse functional components",
	"file:///workspace/.tnt/rules.md":           "# Global Rules\nFollow project guidelines",
}

func TestLoadsRulesFromAllRulesMdFilesInWorkspace(t *testing.T) {
	previousWalk := walkDirsFn
	walkDirsFn = func(ctx context.Context, ide core.IDE) ([]string, error) {
		return []string{
			"file:///workspace/src/rules.md",
			"file:///workspace/src/redux/rules.md",
			"file:///workspace/src/components/rules.md",
			"file:///workspace/.tnt/rules.md",
			"file:///workspace/src/utils/helper.ts",
		}, nil
	}
	t.Cleanup(func() { walkDirsFn = previousWalk })

	readCount := 0
	ide := &codebaseMockIDE{readFile: func(uri string) (string, error) {
		readCount++
		return codebaseRuleContent[uri], nil
	}}
	rules, errorsList := LoadCodebaseRules(context.Background(), ide)
	if len(errorsList) != 0 {
		t.Fatalf("unexpected errors: %+v", errorsList)
	}
	if readCount != 4 {
		t.Fatalf("readFile called %d times, want 4", readCount)
	}
	if len(rules) != 4 {
		t.Fatalf("rules = %d, want 4", len(rules))
	}
	byFile := map[string]core.RuleWithSource{}
	for _, rule := range rules {
		byFile[rule.SourceFile] = rule
		if rule.Source != "colocated-markdown" {
			t.Fatalf("rule source = %q", rule.Source)
		}
	}
	if !strings.Contains(byFile["file:///workspace/src/rules.md"].Rule, "Follow coding standards") {
		t.Fatalf("general rule content missing: %+v", byFile["file:///workspace/src/rules.md"])
	}
	reduxRule := byFile["file:///workspace/src/redux/rules.md"]
	if !strings.Contains(reduxRule.Rule, "Use Redux Toolkit") {
		t.Fatalf("redux rule content missing: %+v", reduxRule)
	}
	// 相对目录被嫁接到显式 glob 上（src/redux/**/*.{ts,tsx}）。
	if globs, ok := reduxRule.Globs.(string); !ok || globs != "src/redux/**/*.{ts,tsx}" {
		t.Fatalf("redux globs = %#v", reduxRule.Globs)
	}
}

func TestHandlesErrorReadingRuleFile(t *testing.T) {
	previousWalk := walkDirsFn
	walkDirsFn = func(ctx context.Context, ide core.IDE) ([]string, error) {
		return []string{
			"file:///workspace/src/rules.md",
			"file:///workspace/src/redux/rules.md",
			"file:///workspace/src/components/rules.md",
			"file:///workspace/.tnt/rules.md",
		}, nil
	}
	t.Cleanup(func() { walkDirsFn = previousWalk })

	ide := &codebaseMockIDE{readFile: func(uri string) (string, error) {
		if uri == "file:///workspace/src/redux/rules.md" {
			return "", errors.New("Failed to read file")
		}
		return codebaseRuleContent[uri], nil
	}}
	rules, errorsList := LoadCodebaseRules(context.Background(), ide)
	if len(rules) != 3 {
		t.Fatalf("rules = %d, want 3", len(rules))
	}
	if len(errorsList) != 1 {
		t.Fatalf("errors = %+v, want 1", errorsList)
	}
	want := "Failed to parse colocated rule file file:///workspace/src/redux/rules.md: Failed to read file"
	if !strings.Contains(errorsList[0].Message, want) {
		t.Fatalf("error message = %q, want contains %q", errorsList[0].Message, want)
	}
}

func TestHandlesErrorWhenWalkDirsFails(t *testing.T) {
	previousWalk := walkDirsFn
	walkDirsFn = func(ctx context.Context, ide core.IDE) ([]string, error) {
		return nil, errors.New("Failed to walk directories")
	}
	t.Cleanup(func() { walkDirsFn = previousWalk })

	ide := &codebaseMockIDE{readFile: func(uri string) (string, error) { return "", nil }}
	rules, errorsList := LoadCodebaseRules(context.Background(), ide)
	if len(rules) != 0 {
		t.Fatalf("rules = %d, want 0", len(rules))
	}
	if len(errorsList) != 1 || !strings.Contains(errorsList[0].Message, "Error loading colocated rule files") {
		t.Fatalf("errors = %+v", errorsList)
	}
}
