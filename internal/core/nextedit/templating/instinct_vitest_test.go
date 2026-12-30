// 文件用途：Instinct 提示词片段构造的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/templating/instinct.vitest.ts
package templating

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestContextSnippetsBlock(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "should format empty context snippets",
			input: "",
			want:  "",
		},
		{
			name: "should format single context snippet with codestral style header",
			input: `+++++ src/utils.ts
function helper() {
  return "test";
}`,
			want: `<|context_file|>: src/utils.ts
<|snippet|>
function helper() {
  return "test";
}`,
		},
		{
			name: "should format multiple context snippets",
			input: `+++++ src/file1.ts
const var1 = "value1";

+++++ src/file2.ts
const var2 = "value2";
function test() {}`,
			want: `<|context_file|>: src/file1.ts
<|snippet|>
const var1 = "value1";

<|context_file|>: src/file2.ts
<|snippet|>
const var2 = "value2";
function test() {}`,
		},
		{
			name:  "should handle context snippet without content",
			input: "+++++ src/empty.ts",
			want:  `<|context_file|>: src/empty.ts`,
		},
		{
			name: "should handle malformed headers gracefully",
			input: `not a header
+++++ src/valid.ts
valid content`,
			want: `not a header
<|context_file|>: src/valid.ts
<|snippet|>
valid content`,
		},
		{
			name: "should handle multiple consecutive headers",
			input: `+++++ src/file1.ts
+++++ src/file2.ts
content after headers`,
			want: `<|context_file|>: src/file1.ts
<|context_file|>: src/file2.ts
<|snippet|>
content after headers`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ContextSnippetsBlock(tc.input); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInstinctCurrentFileContentBlock(t *testing.T) {
	cases := []struct {
		name                    string
		content                 string
		windowStart             int
		windowEnd               int
		cursorPosition          core.Position
		editableRegionStartLine int
		editableRegionEndLine   int
		want                    string
	}{
		{
			name: "should insert cursor and editable region tokens correctly",
			content: `line 0
line 1
line 2
line 3
line 4`,
			windowStart: 0, windowEnd: 4,
			cursorPosition:          core.Position{Line: 2, Character: 4},
			editableRegionStartLine: 1, editableRegionEndLine: 3,
			want: `line 0
<|editable_region_start|>
line 1
line<|user_cursor_is_here|> 2
line 3
<|editable_region_end|>
line 4`,
		},
		{
			name: "should handle cursor at beginning of line",
			content: `line 0
line 1
line 2`,
			windowStart: 0, windowEnd: 2,
			cursorPosition:          core.Position{Line: 1, Character: 0},
			editableRegionStartLine: 0, editableRegionEndLine: 2,
			want: `<|editable_region_start|>
line 0
<|user_cursor_is_here|>line 1
line 2
<|editable_region_end|>`,
		},
		{
			name: "should handle cursor at end of line",
			content: `line 0
line 1
line 2`,
			windowStart: 0, windowEnd: 2,
			cursorPosition:          core.Position{Line: 1, Character: 6},
			editableRegionStartLine: 0, editableRegionEndLine: 2,
			want: `<|editable_region_start|>
line 0
line 1<|user_cursor_is_here|>
line 2
<|editable_region_end|>`,
		},
		{
			name: "should handle single line editable region",
			content: `line 0
line 1
line 2`,
			windowStart: 0, windowEnd: 2,
			cursorPosition:          core.Position{Line: 1, Character: 2},
			editableRegionStartLine: 1, editableRegionEndLine: 1,
			want: `line 0
<|editable_region_start|>
li<|user_cursor_is_here|>ne 1
<|editable_region_end|>
line 2`,
		},
		{
			name: "should handle cursor outside bounds gracefully (this shouldn't happen)",
			content: `line 0
line 1`,
			windowStart: 0, windowEnd: 1,
			cursorPosition:          core.Position{Line: 10, Character: 0},
			editableRegionStartLine: 0, editableRegionEndLine: 1,
			want: `<|editable_region_start|>
line 0
line 1
<|editable_region_end|>`,
		},
		{
			name: "should handle editable region covering entire file",
			content: `line 0
line 1
line 2`,
			windowStart: 0, windowEnd: 2,
			cursorPosition:          core.Position{Line: 1, Character: 0},
			editableRegionStartLine: 0, editableRegionEndLine: 2,
			want: `<|editable_region_start|>
line 0
<|user_cursor_is_here|>line 1
line 2
<|editable_region_end|>`,
		},
		{
			name: "should handle windowing - content outside window not included",
			content: `line 0
line 1
line 2
line 3
line 4`,
			windowStart: 1, windowEnd: 3,
			cursorPosition:          core.Position{Line: 2, Character: 2},
			editableRegionStartLine: 2, editableRegionEndLine: 2,
			want: `line 1
<|editable_region_start|>
li<|user_cursor_is_here|>ne 2
<|editable_region_end|>
line 3`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InstinctCurrentFileContentBlock(
				tc.content,
				tc.windowStart,
				tc.windowEnd,
				tc.editableRegionStartLine,
				tc.editableRegionEndLine,
				tc.cursorPosition,
			)
			if got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestInstinctEditHistoryBlock(t *testing.T) {
	cases := []struct {
		name string
		diff []string
		want string
	}{
		{
			name: "should format empty edit history",
			diff: []string{},
			want: "",
		},
		{
			name: "should format single diff history entry",
			diff: []string{`Index: test.js
===================================================================
--- a/test.js	2023-01-01 10:00:00.000000000 +0000
+++ b/test.js	2023-01-01 10:01:00.000000000 +0000
@@ -1,3 +1,3 @@
 function test() {
-  console.log("old");
+  console.log("new");
 }`},
			want: `User edited file "test.js"

` + "```diff" + `
@@ -1,3 +1,3 @@
 function test() {
-  console.log("old");
+  console.log("new");
 }
` + "```",
		},
		{
			name: "should format multiple diff history entries in unified format",
			diff: []string{`Index: file1.js
===================================================================
--- a/file1.js	2023-01-01 10:00:00.000000000 +0000
+++ b/file1.js	2023-01-01 10:01:00.000000000 +0000
@@ -1 +1 @@
-const old = 1;
+const new = 1;
Index: file2.js
===================================================================
--- a/file2.js	2023-01-01 10:02:00.000000000 +0000
+++ b/file2.js	2023-01-01 10:03:00.000000000 +0000
@@ -1 +1 @@
-let x = "old";
+let x = "new";`},
			want: `User edited file "file1.js"

` + "```diff" + `
@@ -1 +1 @@
-const old = 1;
+const new = 1;
` + "```" + `
User edited file "file2.js"

` + "```diff" + `
@@ -1 +1 @@
-let x = "old";
+let x = "new";
` + "```",
		},
		{
			name: "should format multiple diff history entries",
			diff: []string{`Index: file1.js
===================================================================
--- a/file1.js	2023-01-01 10:00:00.000000000 +0000
+++ b/file1.js	2023-01-01 10:01:00.000000000 +0000
@@ -1 +1 @@
-const old = 1;
+const new = 1;`, `Index: file2.js
===================================================================
--- a/file2.js	2023-01-01 10:02:00.000000000 +0000
+++ b/file2.js	2023-01-01 10:03:00.000000000 +0000
@@ -1 +1 @@
-let x = "old";
+let x = "new";`},
			want: `User edited file "file1.js"

` + "```diff" + `
@@ -1 +1 @@
-const old = 1;
+const new = 1;
` + "```" + `
User edited file "file2.js"

` + "```diff" + `
@@ -1 +1 @@
-let x = "old";
+let x = "new";
` + "```",
		},
		{
			name: "should handle diff with complex filename paths",
			diff: []string{`Index: src/components/Button/Button.tsx
===================================================================
--- a/src/components/Button/Button.tsx	2023-01-01 10:00:00.000000000 +0000
+++ b/src/components/Button/Button.tsx	2023-01-01 10:01:00.000000000 +0000
@@ -1,2 +1,2 @@
-export const Button = () => <button>Old</button>;
+export const Button = () => <button>New</button>;`},
			want: `User edited file "src/components/Button/Button.tsx"

` + "```diff" + `
@@ -1,2 +1,2 @@
-export const Button = () => <button>Old</button>;
+export const Button = () => <button>New</button>;
` + "```",
		},
		{
			name: "should handle diff with new file creation",
			diff: []string{`Index: newfile.js
===================================================================
--- /dev/null	2023-01-01 10:00:00.000000000 +0000
+++ b/newfile.js	2023-01-01 10:01:00.000000000 +0000
@@ -0,0 +1,3 @@
+function newFunction() {
+  return "hello world";
+}`},
			want: `User edited file "newfile.js"

` + "```diff" + `
@@ -0,0 +1,3 @@
+function newFunction() {
+  return "hello world";
+}
` + "```",
		},
		{
			name: "should handle diff with file deletion",
			diff: []string{`Index: deletedfile.js
===================================================================
--- a/deletedfile.js	2023-01-01 10:00:00.000000000 +0000
+++ /dev/null	2023-01-01 10:01:00.000000000 +0000
@@ -1,3 +0,0 @@
-function deletedFunction() {
-  return "goodbye";
-}`},
			want: `User edited file "deletedfile.js"

` + "```diff" + `
@@ -1,3 +0,0 @@
-function deletedFunction() {
-  return "goodbye";
-}
` + "```",
		},
		{
			name: "should handle minimal diff format",
			diff: []string{`Index: simple.txt
===================================================================
@@ -1 +1 @@
-old text
+new text`},
			want: `User edited file "simple.txt"

` + "```diff" + `
@@ -1 +1 @@
-old text
+new text
` + "```",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InstinctEditHistoryBlock(tc.diff); got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
