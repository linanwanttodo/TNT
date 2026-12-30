// 补全后处理去代码围栏测试（翻译自 core/autocomplete/postprocessing/index.vitest.ts）。
//
// 来源：core/autocomplete/postprocessing/index.vitest.ts
package postprocessing

import "testing"

func TestPostprocessCompletionRemoveBackticks(t *testing.T) {
	const mockModel = "test-model"

	cases := []struct {
		name       string
		completion string
		want       string
		wantOK     bool
	}{
		{
			name:       "should remove first line starting with ``` and last line that is ```",
			completion: "```typescript\nfunction hello() {\n  return 'world';\n}\n```",
			want:       "function hello() {\n  return 'world';\n}",
			wantOK:     true,
		},
		{
			name:       "should remove only first line if it starts with ```",
			completion: "```javascript\nconst x = 5;\nconsole.log(x);",
			want:       "const x = 5;\nconsole.log(x);",
			wantOK:     true,
		},
		{
			name:       "should remove only last line if it is ```",
			completion: "const y = 10;\nconsole.log(y);\n```",
			want:       "const y = 10;\nconsole.log(y);",
			wantOK:     true,
		},
		{
			name:       "should not modify completion without backticks",
			completion: "function test() {\n  return true;\n}",
			want:       "function test() {\n  return true;\n}",
			wantOK:     true,
		},
		{
			name:       "should handle completion with backticks in the middle",
			completion: "const str = `template ${literal}`;\nconsole.log(str);",
			want:       "const str = `template ${literal}`;\nconsole.log(str);",
			wantOK:     true,
		},
		{
			name:       "should handle first line with leading whitespace before ```",
			completion: "  ```python\ndef hello():\n  pass\n```",
			want:       "def hello():\n  pass",
			wantOK:     true,
		},
		{
			name:       "should handle last line with whitespace around ```",
			completion: "```\ncode here\n  ```  ",
			want:       "code here",
			wantOK:     true,
		},
		{
			name:       "should handle single line completion",
			completion: "const x = 5;",
			want:       "const x = 5;",
			wantOK:     true,
		},
		{
			name:       "should handle empty completion",
			completion: "",
			want:       "",
			wantOK:     false,
		},
		{
			name:       "should not remove ``` if it's not on its own line at the end",
			completion: "```typescript\nconst x = 5; // end```",
			want:       "const x = 5; // end```",
			wantOK:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := PostprocessCompletion(PostprocessCompletionParams{
				Completion: tc.completion,
				Model:      mockModel,
				Prefix:     "",
				Suffix:     "",
			})
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (result %q)", ok, tc.wantOK, got)
			}
			if got != tc.want {
				t.Fatalf("result = %q, want %q", got, tc.want)
			}
		})
	}
}
