// VirtualTranscript 测试：窗口挂载范围、尾部渲染、测量跳过、选区保持与几何发布。
// 来源：extensions/cli/src/ui/components/VirtualTranscript.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func virtualTestItems(count int) []VirtualItem {
	estimate := 1
	items := make([]VirtualItem, count)
	for i := 0; i < count; i++ {
		items[i] = VirtualItem{Key: "item-" + itoaTest(i), Node: "line " + itoaTest(i), Estimate: &estimate}
	}
	return items
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	if neg {
		out = "-" + out
	}
	return out
}

func visibleKeys(result VirtualTranscriptRenderResult) []string {
	keys := make([]string, 0, len(result.Lines))
	for _, line := range result.Lines {
		keys = append(keys, line)
	}
	return keys
}

func TestVirtualTranscriptMountsNearWindow(t *testing.T) {
	state := NewVirtualTranscriptState()
	result := state.Render(virtualTestItems(100), 50, 10, nil, 0)
	if len(result.Lines) == 0 || result.Lines[0] != "line 50" {
		t.Fatalf("first line = %v, want line 50", result.Lines)
	}
	if result.Metrics.ContentHeight != 100 || result.Metrics.ViewportHeight != 10 {
		t.Fatalf("metrics = %+v", result.Metrics)
	}
	if result.MountedCount >= 60 {
		t.Fatalf("mounted too many rows: %d", result.MountedCount)
	}
	seen := map[string]bool{}
	for _, line := range result.Lines {
		seen[line] = true
	}
	if seen["line 0"] || seen["line 99"] {
		t.Fatalf("mounted edges: %v", result.Lines)
	}
	for _, line := range result.Lines {
		var index int
		for i := range line {
			if line[i] >= '0' && line[i] <= '9' {
				for j := i; j < len(line); j++ {
					index = index*10 + int(line[j]-'0')
				}
				break
			}
		}
		if index < 30 || index > 90 {
			t.Fatalf("outside range: %q", line)
		}
	}
	_ = visibleKeys(result)
}

func TestVirtualTranscriptPaintsTail(t *testing.T) {
	state := NewVirtualTranscriptState()
	result := state.Render(virtualTestItems(100), 90, 10, nil, 0)
	if len(result.Lines) == 0 || result.Lines[len(result.Lines)-1] != "line 99" {
		t.Fatalf("last line = %v", result.Lines)
	}
}

func TestVirtualTranscriptMeasuresOnlyChangedRows(t *testing.T) {
	state := NewVirtualTranscriptState()
	base := virtualTestItems(60)
	state.Render(base, 50, 10, nil, 0)
	state.MeasureCalls = 0
	next := append([]VirtualItem(nil), base...)
	estimate := 1
	next[len(next)-1] = VirtualItem{Key: "item-59", Node: "changed", Estimate: &estimate}
	state.Render(next, 50, 10, nil, 0)
	if state.MeasureCalls >= 4 {
		t.Fatalf("measure calls = %d, want < 4", state.MeasureCalls)
	}
}

func TestVirtualTranscriptOffsetMoveDoesNotRemountAll(t *testing.T) {
	state := NewVirtualTranscriptState()
	items := virtualTestItems(400)
	state.Render(items, 100, 10, nil, 0)
	state.MeasureCalls = 0
	result := state.Render(items, 103, 10, nil, 0)
	if len(result.Lines) >= 40 {
		t.Fatalf("mounted %d rows", len(result.Lines))
	}
}

func TestVirtualTranscriptKeepsSelectionRows(t *testing.T) {
	state := NewVirtualTranscriptState()
	selection := &SelectionRows{Start: 0, End: 1}
	result := state.Render(virtualTestItems(400), 200, 10, selection, 0)
	// 选区条目保持挂载（可复制），视口仍从滚动位置开始。
	mounted := map[string]bool{}
	for _, key := range result.MountedKeys {
		mounted[key] = true
	}
	if !mounted["item-0"] || !mounted["item-1"] || !mounted["item-200"] {
		t.Fatalf("mounted = %v", result.MountedKeys)
	}
	if !strings.Contains(strings.Join(result.Lines, "\n"), "line 200") {
		t.Fatalf("lines = %v", result.Lines)
	}
}

func TestVirtualTranscriptPublishesGeometry(t *testing.T) {
	state := NewVirtualTranscriptState()
	geometry := &VirtualGeometry{}
	state.Geometry = geometry
	state.Render(virtualTestItems(20), 0, 10, nil, 0)
	if !geometry.Content || !geometry.Viewport {
		t.Fatalf("geometry = %+v", geometry)
	}
}

var _ = core.ChatHistoryItem{}
