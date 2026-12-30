// 选择器测试：搜索过滤、高亮选择、无匹配提示、退格恢复与 Esc 取消。
// 另含本子批次测试共用的按键解析与 locale 辅助（前缀 t18 避免与并行线程冲突）。
//
// 来源：extensions/cli/src/ui/Selector.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

type t18KeyHandler interface {
	HandleKey(input string, key lo18Key)
}

// t18ParseKeys 把测试里写的终端按键串解析成归一化按键序列。
func t18ParseKeys(raw string) []lo18Key {
	keys := make([]lo18Key, 0, len(raw))
	runes := []rune(raw)
	var text strings.Builder
	flushText := func() {
		if text.Len() > 0 {
			keys = append(keys, lo18Key{Input: text.String()})
			text.Reset()
		}
	}
	for index := 0; index < len(runes); index++ {
		ch := runes[index]
		if ch == 0x1b {
			flushText()
			if index+1 < len(runes) && runes[index+1] == '[' {
				// 找到 CSI 终止字节 0x40-0x7e
				end := index + 2
				for end < len(runes) && !(runes[end] >= 0x40 && runes[end] <= 0x7e) {
					end++
				}
				if end >= len(runes) {
					break
				}
				seq := string(runes[index : end+1])
				switch seq {
				case "\x1b[A":
					keys = append(keys, lo18Key{UpArrow: true})
				case "\x1b[B":
					keys = append(keys, lo18Key{DownArrow: true})
				case "\x1b[C":
					keys = append(keys, lo18Key{RightArrow: true})
				case "\x1b[D":
					keys = append(keys, lo18Key{LeftArrow: true})
				case "\x1b[Z":
					keys = append(keys, lo18Key{ShiftTab: true, Tab: true})
				case "\x1b[5~":
					keys = append(keys, lo18Key{PageUp: true})
				case "\x1b[6~":
					keys = append(keys, lo18Key{PageDown: true})
				case "\x1b[4;5~":
					keys = append(keys, lo18Key{CtrlEnd: true})
				case "\x1b[200~":
					// 括号粘贴：直到 201~ 之间的内容作为一次文本输入。
					start := end + 1
					scan := start
					for scan+5 <= len(runes) && string(runes[scan:scan+6]) != "\x1b[201~" {
						scan++
					}
					keys = append(keys, lo18Key{Input: string(runes[start:scan])})
					index = scan + 5
					continue
				}
				index = end
				continue
			}
			keys = append(keys, lo18Key{Escape: true})
			continue
		}
		switch ch {
		case '\r', '\n':
			flushText()
			keys = append(keys, lo18Key{Return: true})
		case '\t':
			flushText()
			keys = append(keys, lo18Key{Tab: true})
		case 0x7f, '\b':
			flushText()
			keys = append(keys, lo18Key{Backspace: true})
		default:
			if ch < 0x20 {
				flushText()
				letter := string(rune('a' + ch - 1))
				keys = append(keys, lo18Key{Input: letter, Ctrl: true})
			} else {
				text.WriteRune(ch)
			}
		}
	}
	flushText()
	return keys
}

// t18Send 按顺序把按键串投递给处理器。
func t18Send(handler t18KeyHandler, raw string) {
	for _, key := range t18ParseKeys(raw) {
		handler.HandleKey(key.Input, key)
	}
}

func t18SetLocale(t *testing.T, locale i18n.Locale) {
	t.Helper()
	i18n.SetLocale(locale)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })
}

func TestSelectorSearchable(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	options := []SelectorOption{
		{ID: "add", Name: "Add a model..."},
		{ID: "gpt-4.1", Name: "gpt-4.1", DisplaySuffix: "  (openai)"},
		{ID: "gpt-4o", Name: "gpt-4o", DisplaySuffix: "  (openai)"},
		{ID: "claude-sonnet", Name: "claude-sonnet", DisplaySuffix: "  (anthropic)"},
	}
	renderSelector := func() (*Selector, *[]SelectorOption, *int, *int) {
		var selected []SelectorOption
		cancels := 0
		navigates := 0
		selector := NewSelector(SelectorProps{
			Title:         "Select Model",
			Options:       options,
			SelectedIndex: 0,
			Searchable:    true,
			OnSelect:      func(option SelectorOption) { selected = append(selected, option) },
			OnCancel:      func() { cancels++ },
			OnNavigate:    func(int) { navigates++ },
		})
		return selector, &selected, &cancels, &navigates
	}

	t.Run("narrows the list as the query is typed", func(t *testing.T) {
		selector, _, _, _ := renderSelector()
		if !strings.Contains(selector.View(), "claude-sonnet") {
			t.Fatalf("initial frame missing claude-sonnet")
		}
		t18Send(selector, "gpt")
		frame := selector.View()
		if strings.Contains(frame, "claude-sonnet") {
			t.Fatalf("filtered frame still shows claude-sonnet: %s", frame)
		}
		if !strings.Contains(frame, "gpt-4.1") || !strings.Contains(frame, "gpt-4o") {
			t.Fatalf("filtered frame missing gpt options: %s", frame)
		}
	})

	t.Run("selects the highlighted match, not the option at the old index", func(t *testing.T) {
		selector, selected, _, _ := renderSelector()
		t18Send(selector, "gpt")
		t18Send(selector, "\x1b[B")
		if !strings.Contains(selector.View(), "➤ gpt-4o") {
			t.Fatalf("down did not move highlight to gpt-4o: %s", selector.View())
		}
		t18Send(selector, "\r")
		if len(*selected) != 1 || (*selected)[0].ID != "gpt-4o" {
			t.Fatalf("selected = %+v, want gpt-4o", *selected)
		}
	})

	t.Run("says so when nothing matches", func(t *testing.T) {
		selector, _, _, _ := renderSelector()
		t18Send(selector, "zzz")
		if !strings.Contains(selector.View(), `No match for "zzz"`) {
			t.Fatalf("missing no-match message: %s", selector.View())
		}
	})

	t.Run("restores the full list when the query is deleted", func(t *testing.T) {
		selector, _, _, _ := renderSelector()
		t18Send(selector, "g")
		if strings.Contains(selector.View(), "claude-sonnet") {
			t.Fatalf("expected filter to hide claude-sonnet")
		}
		t18Send(selector, "\x7f")
		if !strings.Contains(selector.View(), "claude-sonnet") {
			t.Fatalf("backspace did not restore full list: %s", selector.View())
		}
	})

	t.Run("cancels on Escape while a query is held", func(t *testing.T) {
		selector, _, cancels, _ := renderSelector()
		t18Send(selector, "gpt")
		t18Send(selector, "\x1b")
		if *cancels != 1 {
			t.Fatalf("onCancel called %d times, want 1", *cancels)
		}
	})
}
