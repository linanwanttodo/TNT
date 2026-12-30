// Ctrl+C 输入清理测试：输入模式下按 Ctrl+C 会清空 composer 的当前输入。
// TS 版断言把 SIGINT 转发给主进程（由两阶段退出处理）；Go 侧 UserInput 的等价行为是
// 清空输入（终端级 SIGINT 由 Bubble Tea 主循环/根模型接管），这里验证可观察的清理结果。
//
// 来源：extensions/cli/src/ui/CtrlCInputClearing.test.tsx
package ui

import "testing"

func TestTNT250CtrlCInputClearing(t *testing.T) {
	cases := []struct {
		name  string
		typed string
	}{
		{name: "clears typed input on Ctrl+C", typed: "hello world"},
		{name: "clears without prior input", typed: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			submitted := 0
			input := NewUserInput(UserInputOptions{
				InputMode:            true,
				Disabled:             false,
				IsWaitingForResponse: false,
				OnSubmit:             func(string, map[string][]byte) { submitted++ },
			})
			if tc.typed != "" {
				input.HandleKey(InputKey{Name: tc.typed, Insertable: true, Sequence: tc.typed})
				if input.Buffer().Text() != tc.typed {
					t.Fatalf("buffer = %q, want %q", input.Buffer().Text(), tc.typed)
				}
			}
			input.HandleKey(InputKey{Name: "c", Ctrl: true})
			if input.Buffer().Text() != "" {
				t.Fatalf("buffer after Ctrl+C = %q, want empty", input.Buffer().Text())
			}
			if submitted != 0 {
				t.Fatalf("onSubmit calls = %d, want 0", submitted)
			}
		})
	}
}
