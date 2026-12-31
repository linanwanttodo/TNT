// 文件用途：工具结果里展示路径的约定：分隔符折叠、语言服务器 URI 到工作区相对路径的转换。
//
// 工具结果是模型会引用并粘进 shell 的文本，所以其中分隔符是产品属性而不是平台细节。
// Windows 形状用字符串构造，让不用反斜杠的 runner 也能验证。
//
// 来源：extensions/cli/src/tools/lspLocations.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestT247LSPLocations(t *testing.T) {
	t.Run("folds both separators", func(t *testing.T) {
		if got := util.ToDisplayPath(`src\agent\atMentions.ts`); got != "src/agent/atMentions.ts" {
			t.Fatalf("got %q", got)
		}
		if got := util.ToDisplayPath("src/agent/atMentions.ts"); got != "src/agent/atMentions.ts" {
			t.Fatalf("got %q", got)
		}
		if got := util.ToDisplayPath(`C:\repo\a.ts`); got != "C:/repo/a.ts" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("describes a file under the workspace relative to it", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		absolute, err := filepath.Abs(filepath.Join(dir, "package.json"))
		if err != nil {
			t.Fatal(err)
		}
		// Windows 上需要标准 file:///C:/... 形式，否则 url.URL 会把盘符当成 host。
		uri := util.LocalPathToUri(absolute)
		if got := tools.DescribeLSPURI(uri); got != "package.json" {
			t.Fatalf("got %q, want %q", got, "package.json")
		}
	})

	t.Run("keeps the server's own path when the file is elsewhere", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		described := tools.DescribeLSPURI("file:///workspace/src/a.ts")
		if described != "/workspace/src/a.ts" {
			t.Fatalf("got %q", described)
		}
		if strings.Contains(described, "file://") || strings.Contains(described, "..") {
			t.Fatalf("unexpected shape %q", described)
		}
	})

	t.Run("passes through what is not a file and marks nothing as unknown", func(t *testing.T) {
		if got := tools.DescribeLSPURI("untitled:Untitled-1"); got != "untitled:Untitled-1" {
			t.Fatalf("got %q", got)
		}
		if got := tools.DescribeLSPURI(""); got != "?" {
			t.Fatalf("got %q", got)
		}
	})
}
