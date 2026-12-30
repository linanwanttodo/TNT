// 模板渲染的 Go 版自检（TS 侧无对应单测）。
// 来源：core/util/handlebars/handlebarUtils.ts, renderTemplatedString.ts
package handlebars

import (
	"strings"
	"testing"
)

func TestRenderTemplatedStringResolvesInputHelpersAndFiles(t *testing.T) {
	template := "user={{input}} ctx={{ctx}} file={{notes/path.md}} missing={{nope.md}}"
	files := map[string]string{
		"file:///ws/notes/path.md": "FILE CONTENTS",
	}
	rendered, err := RenderTemplatedString(
		template,
		map[string]string{"input": "hi"},
		[]NamedHelper{{Name: "ctx", Helper: func(args ...any) string { return "CTX:" + strings.Join(argsToStrs(args), ",") }}},
		func(filepath string) (string, error) {
			if content, ok := files[filepath]; ok {
				return content, nil
			}
			return "", errNotFound
		},
		func(path string) (string, bool) {
			if path == "notes/path.md" {
				return "file:///ws/notes/path.md", true
			}
			return "", false
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := `user=hi ctx=CTX: file=FILE CONTENTS missing=[Error reading file "nope.md"]`
	if rendered != want {
		t.Fatalf("rendered = %q, want %q", rendered, want)
	}
}

func TestPrepareTemplatedFilepathsReportsRequiredProviders(t *testing.T) {
	withLetters, data, providers := PrepareTemplatedFilepaths(
		"{{ctx}} {{input}} {{a/b.txt}} {{a/b.txt}}",
		map[string]string{"input": "x"},
		[]string{"ctx"},
		func(filepath string) (string, error) { return "CONTENT:" + filepath, nil },
		func(path string) (string, bool) { return "file:///" + path, true },
	)
	if len(providers) != 1 || providers[0] != "ctx" {
		t.Fatalf("providers = %v", providers)
	}
	if withLetters != "{{ctx}} {{input}} {{a}} {{b}}" {
		t.Fatalf("withLetterKeys = %q", withLetters)
	}
	if data["a"] != "CONTENT:file:///a/b.txt" || data["b"] != "CONTENT:file:///a/b.txt" {
		t.Fatalf("templateData = %v", data)
	}
}

type errNotFoundType struct{}

func (errNotFoundType) Error() string { return "not found" }

var errNotFound error = errNotFoundType{}

func argsToStrs(args []any) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		out = append(out, arg.(string))
	}
	return out
}
