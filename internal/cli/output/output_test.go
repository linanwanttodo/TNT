// output 包的测试：格式解析、参数拆分、优先级与三种渲染原语。
package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseFormat(t *testing.T) {
	cases := map[string]Format{
		"human": Human,
		"text":  Human,
		"agent": Human,
		"json":  JSON,
		"JSON":  JSON,
		"quiet": Quiet,
		"q":     Quiet,
	}
	for input, want := range cases {
		got, ok := ParseFormat(input)
		if !ok || got != want {
			t.Errorf("ParseFormat(%q) = %v, %v; want %v, true", input, got, ok, want)
		}
	}
	if _, ok := ParseFormat("xml"); ok {
		t.Error("ParseFormat(xml) reported ok, want false")
	}
}

func TestSplit(t *testing.T) {
	rest, flags := Split([]string{"list", "--json", "--status", "running"})
	if !flags.JSON || flags.Quiet {
		t.Errorf("flags = %+v, want JSON only", flags)
	}
	if strings.Join(rest, " ") != "list --status running" {
		t.Errorf("rest = %v", rest)
	}

	rest, flags = Split([]string{"-q", "list"})
	if !flags.Quiet || flags.JSON {
		t.Errorf("flags = %+v, want Quiet only", flags)
	}
	if len(rest) != 1 || rest[0] != "list" {
		t.Errorf("rest = %v", rest)
	}

	rest, flags = Split([]string{"list", "--format", "quiet"})
	if !flags.Quiet {
		t.Errorf("flags = %+v, want Quiet", flags)
	}
	if len(rest) != 1 || rest[0] != "list" {
		t.Errorf("rest = %v", rest)
	}

	rest, flags = Split([]string{"list", "--format=json"})
	if !flags.JSON || len(rest) != 1 {
		t.Errorf("rest = %v, flags = %+v", rest, flags)
	}

	// 无法识别的 --format 原样保留给调用方报错。
	rest, flags = Split([]string{"list", "--format", "xml"})
	if flags.JSON || flags.Quiet {
		t.Errorf("flags = %+v, want none", flags)
	}
	if strings.Join(rest, " ") != "list --format xml" {
		t.Errorf("rest = %v", rest)
	}
}

func TestEffectivePrecedence(t *testing.T) {
	previous := Global()
	t.Cleanup(func() { SetGlobal(previous) })

	SetGlobal(Human)
	if got := (Flags{}).Effective(); got != Human {
		t.Errorf("default = %v, want human", got)
	}
	if got := (Flags{JSON: true}).Effective(); got != JSON {
		t.Errorf("--json = %v, want json", got)
	}
	if got := (Flags{JSON: true, Quiet: true}).Effective(); got != Quiet {
		t.Errorf("both = %v, want quiet", got)
	}
	SetGlobal(Quiet)
	if got := (Flags{}).Effective(); got != Quiet {
		t.Errorf("global = %v, want quiet", got)
	}
	if got := (Flags{JSON: true}).Effective(); got != JSON {
		t.Errorf("explicit --json overrides global = %v", got)
	}
}

func TestWriteJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, map[string]any{"ok": true}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("parse %q: %v", buf.String(), err)
	}
	if parsed["ok"] != true {
		t.Errorf("parsed = %v", parsed)
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Errorf("output = %q, want trailing newline", buf.String())
	}
}

func TestWriteLines(t *testing.T) {
	var buf bytes.Buffer
	WriteLines(&buf, []string{"a", "b"})
	if buf.String() != "a\nb\n" {
		t.Errorf("output = %q", buf.String())
	}
}

func TestWriteTable(t *testing.T) {
	var buf bytes.Buffer
	WriteTable(&buf, []string{"NAME", "STATUS"}, [][]string{
		{"alpha", "ok"},
		{"b", "running"},
	})
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3: %q", len(lines), buf.String())
	}
	if !strings.HasPrefix(lines[0], "NAME") || !strings.HasPrefix(lines[1], "alpha") {
		t.Errorf("lines = %q", lines)
	}
	if !strings.Contains(lines[2], "running") {
		t.Errorf("lines = %q", lines)
	}
}

func TestHints(t *testing.T) {
	var buf bytes.Buffer
	Hintf(&buf, "tnt ls -q  # list ids")
	if buf.String() != "Hint: tnt ls -q  # list ids\n" {
		t.Errorf("Hintf = %q", buf.String())
	}
	buf.Reset()
	ErrorHint(&buf, "unknown goal missing-id", "tnt goals list -q")
	if buf.String() != "Error: unknown goal missing-id. Run `tnt goals list -q`.\n" {
		t.Errorf("ErrorHint = %q", buf.String())
	}
}
