// viewSubdirectory 实现测试：目录不存在时抛出 DirectoryNotFound。
// 来源：core/tools/implementations/viewSubdirectory.vitest.ts
package implementations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestViewSubdirectoryImplThrowsDirectoryNotFoundWhenResolveReturnsNil(t *testing.T) {
	extras := core.ToolExtras{
		IDE: &stubIDE{
			workspaceDirs: []string{"file:///workspace"},
			exists:        false,
		},
	}
	_, err := ViewSubdirectoryImpl(context.Background(), map[string]any{"directory_path": "/non/existent/path"}, extras)
	if err == nil {
		t.Fatal("expected DirectoryNotFound error")
	}
	var tntErr *util.TntError
	if !errors.As(err, &tntErr) {
		t.Fatalf("error type = %T, want *util.TntError", err)
	}
	if tntErr.Reason != util.TntErrorReasonDirectoryNotFound {
		t.Errorf("reason = %q, want %q", tntErr.Reason, util.TntErrorReasonDirectoryNotFound)
	}
}

func TestViewSubdirectoryImplThrowsDirectoryNotFoundWhenFileMissing(t *testing.T) {
	extras := core.ToolExtras{
		IDE: &stubIDE{
			workspaceDirs: []string{"file:///workspace"},
			exists:        false,
		},
	}
	_, err := ViewSubdirectoryImpl(context.Background(), map[string]any{"directory_path": "/some/absolute/path"}, extras)
	if err == nil {
		t.Fatal("expected DirectoryNotFound error")
	}
	var tntErr *util.TntError
	if !errors.As(err, &tntErr) {
		t.Fatalf("error type = %T, want *util.TntError", err)
	}
	if tntErr.Reason != util.TntErrorReasonDirectoryNotFound {
		t.Errorf("reason = %q, want %q", tntErr.Reason, util.TntErrorReasonDirectoryNotFound)
	}
	if !strings.Contains(tntErr.Message, "does not exist or is not accessible") {
		t.Errorf("message = %q, want substring", tntErr.Message)
	}
}
