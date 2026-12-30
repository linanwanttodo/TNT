// 已落盘工具输出路径解析测试。
// 来源：extensions/cli/src/ui/components/toolOutputPreview.test.ts
package components

import "testing"

func TestSavedToolOutputPath(t *testing.T) {
	output := "line\n[Output truncated: 400 lines were omitted. Full output (1234 characters) saved to /tmp/cache/tool-output/abc.txt - Read or Search that file for the part you need.]"
	got, ok := SavedToolOutputPath(output)
	if !ok || got != "/tmp/cache/tool-output/abc.txt" {
		t.Fatalf("path = %q (ok=%v)", got, ok)
	}
	if _, ok := SavedToolOutputPath("artifact saved to /etc/passwd\n"); ok {
		t.Fatal("lookalike must not match")
	}
	if _, ok := SavedToolOutputPath("no marker at all"); ok {
		t.Fatal("missing marker must not match")
	}
}
