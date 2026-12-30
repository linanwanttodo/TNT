// Ctrl+C 行为测试：Selector 在普通、加载中与错误状态下都通过 onCancel 取消，
// 不触发选中。Go 侧直接驱动 Selector.HandleKey（等价 Ink 的 stdin 写入 \u0003）。
//
// 来源：extensions/cli/src/ui/CtrlC.test.tsx
package ui

import "testing"

func TestTNT250CtrlCSelector(t *testing.T) {
	cases := []struct {
		name  string
		props SelectorProps
	}{
		{
			name: "normal",
			props: SelectorProps{
				Title:   "Test",
				Options: []SelectorOption{{ID: "1", Name: "Option 1"}, {ID: "2", Name: "Option 2"}},
				Loading: false,
			},
		},
		{
			name: "loading",
			props: SelectorProps{
				Title:          "Loading Test",
				Options:        nil,
				Loading:        true,
				LoadingMessage: "Loading...",
			},
		},
		{
			name: "error",
			props: SelectorProps{
				Title:   "Error Test",
				Options: nil,
				Loading: false,
				Error:   "Something went wrong",
			},
		},
	}
	for _, tc := range cases {
		t.Run("calls onCancel when Ctrl+C is pressed during "+tc.name, func(t *testing.T) {
			cancelCalls := 0
			selectCalls := 0
			props := tc.props
			props.OnCancel = func() { cancelCalls++ }
			props.OnSelect = func(SelectorOption) { selectCalls++ }
			props.OnNavigate = func(int) {}
			selector := NewSelector(props)
			selector.HandleKey("c", lo18Key{Ctrl: true})
			if cancelCalls != 1 {
				t.Fatalf("onCancel calls = %d, want 1", cancelCalls)
			}
			if selectCalls != 0 {
				t.Fatalf("onSelect calls = %d, want 0", selectCalls)
			}
		})
	}
}
