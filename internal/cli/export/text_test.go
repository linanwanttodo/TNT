// 导出文本工具测试：HTML 转义、终端列宽、按列截断、行拆分与单行化。
// 来源：extensions/cli/src/export/text.test.ts
package export

import (
	"reflect"
	"testing"
)

func TestEscapeHTMLEscapesMarkupCharacters(t *testing.T) {
	if got := EscapeHTML("<img src=\"x\" onerror='y'>&"); got != "&lt;img src=&quot;x&quot; onerror=&#39;y&#39;&gt;&amp;" {
		t.Fatalf("EscapeHTML = %q", got)
	}
	if got := EscapeHTML("read src/a.ts\nok"); got != "read src/a.ts\nok" {
		t.Fatalf("EscapeHTML ordinary = %q", got)
	}
}

func TestDisplayWidthCountsCJKAsTwo(t *testing.T) {
	cases := map[string]int{"ab": 2, "字号": 4, "a字": 3}
	for input, want := range cases {
		if got := DisplayWidth(input); got != want {
			t.Errorf("DisplayWidth(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestTruncateToWidth(t *testing.T) {
	if got := TruncateToWidth("hello", 10); got != "hello" {
		t.Fatalf("fits = %q", got)
	}
	if got := TruncateToWidth("abcdefghij", 8); got != "abcde..." {
		t.Fatalf("ascii cut = %q", got)
	}
	text := "字号字号字号"
	if got := DisplayWidth(text); got != 12 {
		t.Fatalf("displayWidth = %d", got)
	}
	if got := TruncateToWidth(text, 8); got != "字号..." {
		t.Fatalf("cjk cut = %q", got)
	}
	long := "这是一段很长的中文标题用于测试截断行为"
	for columns := 1; columns <= 20; columns++ {
		if width := DisplayWidth(TruncateToWidth(long, columns)); width > columns {
			t.Fatalf("columns %d produced width %d", columns, width)
		}
	}
	if got := TruncateToWidth("abcdef", 3); got != "abc" {
		t.Fatalf("no marker room = %q", got)
	}
	if got := TruncateToWidth("abcdef", 0); got != "" {
		t.Fatalf("zero columns = %q", got)
	}
}

func TestSplitLinesAcceptsEveryNewlineConvention(t *testing.T) {
	if got := SplitLines("a\r\nb\rc\nd\n"); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("SplitLines = %#v", got)
	}
	if got := SplitLines(""); !reflect.DeepEqual(got, []string{""}) {
		t.Fatalf("SplitLines empty = %#v", got)
	}
}

func TestSingleLineCollapsesWhitespace(t *testing.T) {
	if got := SingleLine("  read\n the \t file  "); got != "read the file" {
		t.Fatalf("SingleLine = %q", got)
	}
}
