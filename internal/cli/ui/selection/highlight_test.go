// selection/highlight 的单元测试，逐条对应 TS 的 highlight.test.ts。
//
// 来源：extensions/cli/src/ui/selection/highlight.test.ts
package selection

import "testing"

type styledLineCall struct {
	method string
	index  int
	color  string
}

type fakeStyledLine struct {
	calls *[]styledLineCall
}

func (f fakeStyledLine) SetBackgroundColor(index int, color string) {
	*f.calls = append(*f.calls, styledLineCall{"bg", index, color})
}

func (f fakeStyledLine) SetForegroundColor(index int, color string) {
	*f.calls = append(*f.calls, styledLineCall{"fg", index, color})
}

func resetHighlightState() {
	SetTerminalFocused(true)
	SetSelectionPalette(SelectionPalette{
		Focused:   SelectionColors{Background: "white", Foreground: "black"},
		Unfocused: SelectionColors{Background: "gray", Foreground: "black"},
	})
}

func TestHighlightPaintsFocusedPair(t *testing.T) {
	resetHighlightState()
	var calls []styledLineCall
	SelectionStyle(fakeStyledLine{calls: &calls}, 3)
	want := []styledLineCall{{"bg", 3, "white"}, {"fg", 3, "black"}}
	if len(calls) != len(want) {
		t.Fatalf("calls = %+v", calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("call %d = %+v, want %+v", i, calls[i], want[i])
		}
	}
}

func TestHighlightUnfocusedUsesQuieterBlock(t *testing.T) {
	resetHighlightState()
	SetTerminalFocused(false)
	if IsTerminalFocused() {
		t.Fatal("expected unfocused")
	}
	got := CurrentSelectionColors()
	if got != (SelectionColors{Background: "gray", Foreground: "black"}) {
		t.Fatalf("got %+v", got)
	}
}

// 对应 TS 测试里传入的最小 theme 结构。
type paletteTheme struct {
	Text       struct{ Primary, Secondary, Inverse string }
	Background struct{ Composer string }
}

func TestHighlightPaletteFromTheme(t *testing.T) {
	dark := paletteTheme{
		Text:       struct{ Primary, Secondary, Inverse string }{"white", "gray", "black"},
		Background: struct{ Composer string }{"#444444"},
	}
	darkPalette := PaletteFromTheme(dark)
	if darkPalette.Focused != (SelectionColors{Background: "white", Foreground: "black"}) {
		t.Fatalf("dark focused = %+v", darkPalette.Focused)
	}
	if darkPalette.Unfocused != (SelectionColors{Background: "#444444", Foreground: "white"}) {
		t.Fatalf("dark unfocused = %+v", darkPalette.Unfocused)
	}

	light := paletteTheme{
		Text:       struct{ Primary, Secondary, Inverse string }{"#181818", "gray", "#ffffff"},
		Background: struct{ Composer string }{"#e4e4e4"},
	}
	lightPalette := PaletteFromTheme(light)
	if lightPalette.Focused != (SelectionColors{Background: "#181818", Foreground: "#ffffff"}) {
		t.Fatalf("light focused = %+v", lightPalette.Focused)
	}
}
