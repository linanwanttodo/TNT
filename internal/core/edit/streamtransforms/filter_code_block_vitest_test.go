// 测试：filterCodeBlockLines 的围栏剥离与嵌套 markdown 识别。
//
// 来源：core/edit/streamTransforms/filterCodeBlock.vitest.ts
package streamtransforms

import (
	"iter"
	"reflect"
	"testing"
)

func linesSeq(lines []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}

func collectLines(seq iter.Seq[string]) []string {
	out := []string{}
	for line := range seq {
		out = append(out, line)
	}
	return out
}

func TestFilterCodeBlockLines(t *testing.T) {
	cases := []struct {
		name     string
		input    []string
		filepath string
		want     []string
	}{
		{
			"unfenced code",
			[]string{"const x = 5;"},
			"",
			[]string{"const x = 5;"},
		},
		{
			"unfenced code with a code block",
			[]string{"const x = 5;", "```bash", "ls -al", "```"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```"},
		},
		{
			"unfenced code with two code blocks",
			[]string{"const x = 5;", "```bash", "ls -al", "```", "```bash", "ls -al", "```"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```", "```bash", "ls -al", "```"},
		},
		{
			"remove lines before first valid line",
			[]string{"```ts", "const x = 5;"},
			"",
			[]string{"const x = 5;"},
		},
		{
			"remove outer blocks",
			[]string{"```ts", "const x = 5;", "```"},
			"",
			[]string{"const x = 5;"},
		},
		{
			"leave inner blocks intact",
			[]string{"```md", "const x = 5;", "```bash", "ls -al", "```", "```"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```"},
		},
		{
			"ignore ticks inside code blocks",
			[]string{
				"```typescript",
				"it(\"should handle included inner ticks\", async () => {",
				" const linesGenerator = await getLineGenerator([`",
				" \"```md\"",
				" \"const x = 5;\"",
				" \"```bash\"",
				" \"echo ```test```\"",
				" \"```\"",
				" \"```\"",
				"]);",
				"```",
			},
			"",
			[]string{
				"it(\"should handle included inner ticks\", async () => {",
				" const linesGenerator = await getLineGenerator([`",
				" \"```md\"",
				" \"const x = 5;\"",
				" \"```bash\"",
				" \"echo ```test```\"",
				" \"```\"",
				" \"```\"",
				"]);",
			},
		},
		{
			"included inner ticks",
			[]string{"```md", "const x = 5;", "```bash", "echo ```test```", "```", "```"},
			"",
			[]string{"const x = 5;", "```bash", "echo ```test```", "```"},
		},
		{
			"single inner blocks intact without trailing text",
			[]string{"```md", "const x = 5;", "```bash", "ls -al", "```", "```", "trailing text"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```"},
		},
		{
			"double inner blocks intact without trailing text",
			[]string{"```md", "const x = 5;", "```bash", "ls -al", "```", "const y = 10;", "```sh", "echo `hello world`", "```", "```", "trailing text"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```", "const y = 10;", "```sh", "echo `hello world`", "```"},
		},
		{
			"inner blocks intact without leading or trailing text",
			[]string{"[CODE]", "const x = 5;", "```bash", "ls -al", "```", "[/CODE]", "trailing text"},
			"",
			[]string{"const x = 5;", "```bash", "ls -al", "```"},
		},
		{
			"markdown files with nested code blocks including filename",
			[]string{"```markdown README.md", "# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```", "```"},
			"README.md",
			[]string{"# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```"},
		},
		{
			"markdown files with nested code blocks excluding filename",
			[]string{"```markdown README.md", "# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```", "```"},
			"",
			[]string{"# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```"},
		},
		{
			"non-markdown files with filepath parameter",
			[]string{"```", "function test() {", "  return 'hello';", "}", "```"},
			"test.js",
			[]string{"function test() {", "  return 'hello';", "}"},
		},
		{
			"simple markdown code blocks",
			[]string{"```", "Here's some code:", "```", "function example() {", "  console.log('test');", "}", "```"},
			"README.md",
			[]string{"Here's some code:", "```", "function example() {", "  console.log('test');", "}", "```"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectLines(FilterCodeBlockLines(linesSeq(tc.input), tc.filepath))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
