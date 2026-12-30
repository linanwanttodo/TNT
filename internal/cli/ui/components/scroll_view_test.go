// ScrollView 测试：按视口高度裁剪并应用行偏移，报告真实内容与视口高度。
// 来源：extensions/cli/src/ui/components/ScrollView.test.tsx
package components

import (
	"fmt"
	"testing"
)

func c192ScrollTestLines(count int) []string {
	lines := make([]string, count)
	for i := 0; i < count; i++ {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	return lines
}

func TestScrollViewClipsAndOffsets(t *testing.T) {
	visible, _ := RenderScrollView(c192ScrollTestLines(40), ScrollViewOptions{
		ScrollTop:      5,
		ViewportHeight: 10,
	})
	if len(visible) != 10 {
		t.Fatalf("visible lines = %d, want 10", len(visible))
	}
	if visible[0] != "line 5" {
		t.Fatalf("first line = %q, want line 5", visible[0])
	}
	if visible[len(visible)-1] != "line 14" {
		t.Fatalf("last line = %q, want line 14", visible[len(visible)-1])
	}
}

func TestScrollViewReportsMetrics(t *testing.T) {
	_, metrics := RenderScrollView(c192ScrollTestLines(40), ScrollViewOptions{
		ScrollTop:      0,
		ViewportHeight: 10,
	})
	if metrics.ContentHeight != 40 || metrics.ViewportHeight != 10 {
		t.Fatalf("metrics = %+v, want {40 10}", metrics)
	}
}
