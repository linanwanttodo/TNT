// 原生剪贴板助手在 Go 侧的降级行为测试。
//
// 来源：extensions/cli/src/utils/nativeClipboard.ts
package utils

import "testing"

func TestGetNativeClipboardImageUnavailable(t *testing.T) {
	// Go 无法加载 .node 插件，必须稳定返回不可用而不是 panic，调用方才能继续走命令兜底。
	bytes, ok := GetNativeClipboardImage()
	if ok || bytes != nil {
		t.Fatalf("got (%v, %v), want (nil, false)", bytes, ok)
	}
}
