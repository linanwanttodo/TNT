// 测试：describeSearchFailure 提示文案与 findSearchMatch 四级策略。
//
// 来源：core/edit/searchAndReplace/findSearchMatch.vitest.ts
package searchandreplace

import (
	"regexp"
	"strings"
	"testing"
)

func TestDescribeSearchFailure(t *testing.T) {
	t.Run("points at the closest line", func(t *testing.T) {
		content := "line one\nfunction foo(a, b) {\n  return a;\n}\n"
		text := DescribeSearchFailure(content, "function foo(a) {")
		if !strings.Contains(text, `Searched for the line "function foo(a) {"`) {
			t.Errorf("missing quoted search: %s", text)
		}
		if !strings.Contains(text, "at line 2") {
			t.Errorf("missing line number: %s", text)
		}
		if !strings.Contains(text, "   2| function foo(a, b) {") {
			t.Errorf("missing snippet line: %s", text)
		}
		if !strings.Contains(text, "Read the file again") {
			t.Errorf("missing trailing advice: %s", text)
		}
	})

	t.Run("anchors on first non-empty line", func(t *testing.T) {
		content := "const x = 1;\nfunction bar() {}\n"
		text := DescribeSearchFailure(content, "\nfunction bar(a) {}\n")
		if !strings.Contains(text, `Searched for the line "function bar(a) {}"`) {
			t.Errorf("missing anchor: %s", text)
		}
		if !strings.Contains(text, "function bar() {}") {
			t.Errorf("missing snippet: %s", text)
		}
	})

	t.Run("bounds quoted search and snippet", func(t *testing.T) {
		longLine := "function longName(" + strings.Repeat("a", 300) + ") {"
		content := longLine + "\nconst x = 1;\nconst y = 2;\nconst z = 3;\nconst w = 4;\nconst v = 5;\n"
		text := DescribeSearchFailure(content, longLine+"\n  body();")
		if !strings.Contains(text, "...") {
			t.Errorf("missing ellipsis: %s", text)
		}
		if strings.Contains(text, longLine) {
			t.Errorf("long line not truncated: %s", text)
		}
		snippetRe := regexp.MustCompile(`(?m)^\s+\d+\|`)
		if n := len(snippetRe.FindAllString(text, -1)); n > 5 {
			t.Errorf("snippet too long: %d lines", n)
		}
	})

	t.Run("says so plainly when nothing is similar", func(t *testing.T) {
		text := DescribeSearchFailure("totally different content here", "zzqqxx-wombat-1234")
		if !strings.Contains(text, "nothing in the file's 1 lines is close to it") {
			t.Errorf("missing plain message: %s", text)
		}
		if !strings.Contains(text, "Read the file again") {
			t.Errorf("missing advice: %s", text)
		}
	})
}

func TestFindSearchMatch(t *testing.T) {
	type want struct {
		start, end int
		strategy   string
	}
	cases := []struct {
		name    string
		content string
		search  string
		want    *want
	}{
		// 空搜索
		{"empty string", "some file content", "", &want{0, 0, "emptySearch"}},
		{"whitespace only", "some file content", "   \n\t  ", &want{0, 0, "emptySearch"}},
		{"empty content empty search", "", "", &want{0, 0, "emptySearch"}},
		// 精确匹配
		{"exact at beginning", "hello world", "hello", &want{0, 5, "exactMatch"}},
		{"exact in middle", "hello world test", "world", &want{6, 11, "exactMatch"}},
		{"exact at end", "hello world", "world", &want{6, 11, "exactMatch"}},
		{"exact multiline", "line1\nline2\nline3", "line2\nline3", &want{6, 17, "exactMatch"}},
		{"exact special chars", `function test() { return "hello"; }`, `{ return "hello"; }`, &want{16, 35, "exactMatch"}},
		{"first occurrence", "test test test", "test", &want{0, 4, "exactMatch"}},
		{"case sensitive falls to insensitive", "Hello World", "hello", &want{0, 5, "caseInsensitiveMatch"}},
		// 裁剪匹配
		{"trimmed fallback", "hello world", "  hello  ", &want{0, 5, "trimmedMatch"}},
		{"trimmed tabs and newlines", "function test() {}", "\t\nfunction test()\n\t", &want{0, 15, "trimmedMatch"}},
		{"complex trimming", "const x = 5;", "   \n\t  const x = 5;  \t\n  ", &want{0, 12, "trimmedMatch"}},
		// 忽略大小写
		{"mixed case variable", "const myVariable = 42;", "const MYVARIABLE = 42;", &want{0, 22, "caseInsensitiveMatch"}},
		{"mixed case function", "function HandleClick() {", "function handleclick() {", &want{0, 24, "caseInsensitiveMatch"}},
		// 忽略空白
		{"different whitespace", "function test() {\n  return true;\n}", "function test(){return true;}", &want{0, 34, "whitespaceIgnoredMatch"}},
		{"mixed whitespace", "if (condition) {\n    doSomething();\n}", "if(condition){doSomething();}", &want{0, 37, "whitespaceIgnoredMatch"}},
		{"tabs vs spaces", "function test() {\n\treturn 42;\n}", "function test() {\n    return 42;\n}", &want{0, 31, "whitespaceIgnoredMatch"}},
		{"partial match in larger content", "before\nfunction test() {\n  return true;\n}\nafter", "function test(){return true;}", &want{7, 41, "whitespaceIgnoredMatch"}},
		{"empty search with whitespace", "some content", "   \t\n   ", &want{0, 0, "emptySearch"}},
		{"nested json whitespace", "{\n  \"key\": \"value\",\n  \"nested\": {\n    \"prop\": 123\n  }\n}", `{"key":"value","nested":{"prop":123}}`, &want{0, 55, "whitespaceIgnoredMatch"}},
		{"complex indentation", "import React from 'react';\n\nfunction MyComponent() {\n  const handleClick = () => {\n    console.log('clicked');\n  };\n  return <button onClick={handleClick}>Click me</button>;\n}\n\nexport default MyComponent;", `const handleClick=()=>{console.log('clicked');};`, &want{55, 115, "whitespaceIgnoredMatch"}},
		{"mixed line endings and special chars", "<!DOCTYPE html>\r\n<html>\r\n  <body>\r\n    <div id=\"app\">\r\n      <p>Hello & goodbye</p>\r\n    </div>\r\n  </body>\r\n</html>", `<divid="app"><p>Hello&goodbye</p></div>`, &want{39, 95, "whitespaceIgnoredMatch"}},
		{"surrounded by different whitespace", "\tconst data = {\n\t\tname: \"John\",\n\t\tage: 30,\n\t\taddress: {\n\t\t\tstreet: \"Main St\",\n\t\t\tcity: \"NYC\"\n\t\t}\n\t};", `address:{street:"MainSt",city:"NYC"}`, &want{45, 96, "whitespaceIgnoredMatch"}},
		// UTF-16 码元计数
		{"unicode characters", "const message = {\n  greeting: \"Hello 👋\",\n  emoji: \"🚀\",\n  unicode: \"café\",\n  symbol: \"∑\"\n};", `emoji:"🚀",unicode:"café",symbol:"∑"`, &want{44, 89, "whitespaceIgnoredMatch"}},
		{"nested blocks varying indentation", "class Calculator {\n    add(a, b) {\n        if (typeof a === 'number' && typeof b === 'number') {\n            return a + b;\n        }\n        throw new Error('Invalid input');\n    }\n\n    multiply(x, y) {\n        return x * y;\n    }\n}", `if(typeofa==='number'&&typeofb==='number'){returna+b;}`, &want{43, 132, "whitespaceIgnoredMatch"}},
		{"regex-like escaped characters", "const pattern = /\\d+\\.\\d+/g;\nconst test = \"123.456\";\nif (pattern.test(test)) {\n  console.log(\"Match found\");\n}", `consttest="123.456";if(pattern.test(test)){console.log("Matchfound");}`, &want{29, 110, "whitespaceIgnoredMatch"}},
		{"sql content", "SELECT users.name,\n       users.email,\n       profiles.bio\nFROM users\nINNER JOIN profiles ON users.id = profiles.user_id\nWHERE users.active = true\nORDER BY users.name;", "SELECTusers.name,users.email,profiles.bioFROMusersINNERJOINprofiles", &want{0, 89, "whitespaceIgnoredMatch"}},
		{"rare whitespace", "function\fprocess\vdata(input) {\u00a0\n\treturn\u2000input.trim();\u2009\n}", "functionprocessdata(input){returninput.trim();}", &want{0, 56, "whitespaceIgnoredMatch"}},
		{"crlf script", "@echo off\r\nset PATH=%PATH%;C:\\tools\r\nif \"%1\"==\"\" (\r\n    echo Usage: script.bat filename\r\n    exit /b 1\r\n)\r\necho Processing %1...\r\necho Done.", "if\"%1\"==\"\"(echo Usage: script.bat filename exit/b 1)", &want{37, 105, "whitespaceIgnoredMatch"}},
		{"deeply nested json", "{\n  \"config\": {\n    \"database\": {\n      \"host\": \"localhost\",\n      \"port\": 5432,\n      \"credentials\": {\n        \"username\": \"admin\",\n        \"password\": \"secret\"\n      },\n      \"options\": {\n        \"ssl\": true,\n        \"timeout\": 30000\n      }\n    }\n  }\n}", `"credentials":{"username":"admin","password":"secret"},"options":{"ssl":true,"timeout":30000}`, &want{87, 243, "whitespaceIgnoredMatch"}},
		{"xml attribute spacing", "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<root>\n  <item id = \"1\"   type= \"primary\" >\n    <name>Test Item</name>\n    <value   unit=\"px\" >100</value>\n  </item>\n</root>", `<itemid="1"type="primary"><name>TestItem</name><valueunit="px">100</value></item>`, &want{48, 155, "whitespaceIgnoredMatch"}},
		{"math expressions", "const result = (a + b) * c - d / e;\nconst complex = Math.sqrt(  x ** 2   +   y ** 2  );\nconst formula = ( ( a + b ) * ( c - d ) ) / ( e + f );", `constcomplex=Math.sqrt(x**2+y**2);constformula=((a+b)*(c-d))/(e+f);`, &want{36, 142, "whitespaceIgnoredMatch"}},
		{"comments and code", "/* Multi-line comment\n   with varying indentation */\nfunction processData(input) {\n    // Single line comment\n    const cleaned = input.trim();\n    /* Another comment */\n    return cleaned.toLowerCase();\n}", `/*Multi-linecommentwithvaryingindentation*/functionprocessData(input){//Singlelinecommentconstcleaned=input.trim();/*Anothercomment*/returncleaned.toLowerCase();}`, &want{0, 205, "whitespaceIgnoredMatch"}},
		// 无匹配
		{"no strategy matches", "hello world", "goodbye", nil},
		{"completely different", "function test() { return true; }", "class MyClass { }", nil},
		{"search longer than file", "short", "this is much longer than the file content", nil},
		{"empty file non-empty search", "", "something", nil},
		// 边界
		{"single char", "a", "a", &want{0, 1, "exactMatch"}},
		{"unicode emoji", "Hello 🌍 World", "🌍", &want{6, 8, "exactMatch"}},
		{"newlines and carriage returns", "line1\r\nline2\nline3", "\r\nline2", &want{5, 12, "exactMatch"}},
		{"very long content", strings.Repeat("a", 10000) + "target" + strings.Repeat("b", 10000), "target", &want{10000, 10006, "exactMatch"}},
		// 策略优先级
		{"prefer exact", "hello world hello", "hello", &want{0, 5, "exactMatch"}},
		{"prefer trimmed", "hello world", "  hello  ", &want{0, 5, "trimmedMatch"}},
		{"fallback order", "function test() {\n  return true;\n}", "  function test(){return true;}  ", &want{0, 34, "whitespaceIgnoredMatch"}},
		// 真实代码
		{"js function", "function calculateSum(a, b) {\n  const result = a + b;\n  return result;\n}", "function calculateSum(a, b) {\n  const result = a + b;\n  return result;\n}", &want{0, 72, "exactMatch"}},
		{"html formatting", "<div class=\"container\">\n  <p>Hello World</p>\n</div>", `<div class="container"><p>Hello World</p></div>`, &want{0, 51, "whitespaceIgnoredMatch"}},
		{"css rules", ".button {\n  background-color: blue;\n  color: white;\n}", `.button{background-color:blue;color:white;}`, &want{0, 53, "whitespaceIgnoredMatch"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FindSearchMatch(tc.content, tc.search)
			if tc.want == nil {
				if ok {
					t.Fatalf("expected no match, got %+v", got)
				}
				return
			}
			if !ok {
				t.Fatalf("expected match, got none")
			}
			if got.StartIndex != tc.want.start || got.EndIndex != tc.want.end || got.StrategyName != tc.want.strategy {
				t.Fatalf("got %+v, want start=%d end=%d strategy=%s", got, tc.want.start, tc.want.end, tc.want.strategy)
			}
		})
	}
}
