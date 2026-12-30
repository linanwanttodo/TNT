// 凭据路径拒绝测试：所有读文件的提供者用同一方式拒绝 .env 等敏感文件。
//
// 来源：core/context/providers/securityRedaction.vitest.ts
package providers

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

const securityTestSecret = "API_KEY=do-not-lease-this-to-a-model"

const securityTestSecretURI = "file:///workspace/project/.env"

type securityTestIDE struct {
	core.IDE
}

func (f *securityTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"file:///workspace/project"}, nil
}

func (f *securityTestIDE) GetOpenFiles(ctx context.Context) ([]string, error) {
	return []string{securityTestSecretURI}, nil
}

func (f *securityTestIDE) GetPinnedFiles(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (f *securityTestIDE) GetProblems(ctx context.Context, fileURI string) ([]core.Problem, error) {
	return []core.Problem{{
		Filepath: securityTestSecretURI,
		Message:  "missing semicolon",
		Range: core.Range{
			Start: core.Position{Line: 1, Character: 0},
			End:   core.Position{Line: 2, Character: 0},
		},
	}}, nil
}

func (f *securityTestIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	if uri == securityTestSecretURI {
		return securityTestSecret, nil
	}
	return "export const a = 1;", nil
}

func securityTestExtras() core.ContextProviderExtras {
	return core.ContextProviderExtras{
		IDE:          &securityTestIDE{},
		SelectedCode: []core.RangeInFile{},
	}
}

func expectRedacted(t *testing.T, items []core.ContextItem) {
	t.Helper()
	if len(items) == 0 {
		t.Fatalf("expected at least one item")
	}
	contents := make([]string, 0, len(items))
	for _, item := range items {
		contents = append(contents, item.Content)
	}
	joined := strings.Join(contents, "\n")
	if !strings.Contains(joined, "cannot be viewed for security reasons") {
		t.Fatalf("expected redaction message, got %q", joined)
	}
	if strings.Contains(joined, securityTestSecret) {
		t.Fatalf("secret leaked in content: %q", joined)
	}
	// 条目仍带文件名，让用户看到被拒绝的是什么。
	identifier := items[0].Description
	if items[0].URI != nil && items[0].URI.Value != "" {
		identifier = items[0].URI.Value
	}
	if !strings.Contains(identifier, ".env") {
		t.Fatalf("identifier %q should contain .env", identifier)
	}
}

func TestEveryFileReadingProviderRefusesCredentialFiles(t *testing.T) {
	t.Run("covers @file", func(t *testing.T) {
		provider := NewFileContextProvider(map[string]any{})
		items, err := provider.GetContextItems(context.Background(), securityTestSecretURI, securityTestExtras())
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		expectRedacted(t, items)
	})

	t.Run("covers @problems", func(t *testing.T) {
		provider := NewProblemsContextProvider(map[string]any{})
		items, err := provider.GetContextItems(context.Background(), "", securityTestExtras())
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		expectRedacted(t, items)
	})

	t.Run("covers @openfile", func(t *testing.T) {
		provider := NewOpenFilesContextProvider(map[string]any{})
		items, err := provider.GetContextItems(context.Background(), "", securityTestExtras())
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		expectRedacted(t, items)
	})

	t.Run("reads an ordinary file, so the refusal is not a blanket block", func(t *testing.T) {
		provider := NewFileContextProvider(map[string]any{})
		items, err := provider.GetContextItems(context.Background(), "file:///workspace/project/src/main.ts", securityTestExtras())
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if len(items) != 1 || !strings.Contains(items[0].Content, "export const a = 1;") {
			t.Fatalf("items = %+v", items)
		}
	})
}
