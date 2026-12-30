// Unified diff 应用测试（翻译自 core/edit/lazy/unifiedDiffApply.vitest.ts）。
//
// 来源：core/edit/lazy/unifiedDiffApply.vitest.ts
package lazy

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func udl(typ, line string) core.DiffLine {
	return core.DiffLine{DiffObject: core.DiffObject{Type: typ}, Line: line}
}

func assertUnifiedDiff(t *testing.T, got, want []core.DiffLine) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d\ngot=%#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Type != want[i].Type || got[i].Line != want[i].Line {
			t.Fatalf("at %d: got %#v want %#v", i, got[i], want[i])
		}
	}
}

func TestIsUnifiedDiffFormat(t *testing.T) {
	t.Run("should return true for valid unified diff format", func(t *testing.T) {
		validDiff := strings.Join([]string{
			"--- original.txt",
			"+++ modified.txt",
			"@@ -1,3 +1,4 @@",
			" line1",
			"-line2",
			"+newline2",
			"+newline3",
			" line3",
		}, "\n")
		if !IsUnifiedDiffFormat(validDiff) {
			t.Fatal("expected true")
		}
	})

	t.Run("should return false for empty diff", func(t *testing.T) {
		if IsUnifiedDiffFormat("") {
			t.Fatal("expected false")
		}
	})

	t.Run("should return false for diff without hunk header", func(t *testing.T) {
		invalidDiff := strings.Join([]string{
			"--- original.txt",
			"+++ modified.txt",
			"+line1",
			"-line2",
			"+line3",
		}, "\n")
		if IsUnifiedDiffFormat(invalidDiff) {
			t.Fatal("expected false")
		}
	})

	t.Run("should return false for diff without valid content", func(t *testing.T) {
		invalidDiff := strings.Join([]string{
			"--- original.txt",
			"+++ modified.txt",
			"@@ -1,3 +1,4 @@",
		}, "\n")
		if IsUnifiedDiffFormat(invalidDiff) {
			t.Fatal("expected false")
		}
	})

	t.Run("should return true even without file headers if hunk headers exist", func(t *testing.T) {
		diffWithoutFileHeaders := strings.Join([]string{
			"@@ -1,3 +1,4 @@",
			" line1",
			"-line2",
			"+newline2",
			"+newline3",
			" line3",
		}, "\n")
		if !IsUnifiedDiffFormat(diffWithoutFileHeaders) {
			t.Fatal("expected true")
		}
	})

	t.Run("should return true in case of empty lines", func(t *testing.T) {
		diffWithoutFileHeaders := strings.Join([]string{
			"@@ -1,3 +1,4 @@",
			" line1",
			"",
			"-line2",
			"+newline2",
			"",
			" line3",
		}, "\n")
		if !IsUnifiedDiffFormat(diffWithoutFileHeaders) {
			t.Fatal("expected true")
		}
	})
}

func TestApplyUnifiedDiff(t *testing.T) {
	t.Run("should correctly apply a add line of unified diff", func(t *testing.T) {
		sourceCode := strings.Join([]string{
			`func main() {`,
			`    scanner := bufio.NewScanner(os.Stdin)`,
			`    fmt.Println("Calculator started! Available operations:")`,
			`    fmt.Println("  +  : Addition")`,
			`    fmt.Println("  -  : Subtraction")`,
			`    fmt.Println("  *  : Multiplication")`,
			`    fmt.Println("  /  : Division")`,
			`    fmt.Println("  ^  : Power")`,
			`    fmt.Println("  √  : Square root (use only one number)")`,
			`}`,
			`// End of file`,
		}, "\n")
		diffText := strings.Join([]string{
			"--- original.go",
			"+++ updated.go",
			"@@ -30,6 +30,7 @@",
			`     fmt.Println("  /  : Division")`,
			`     fmt.Println("  ^  : Power")`,
			`     fmt.Println("  √  : Square root (use only one number)")`,
			`+    fmt.Println("  log: Logarithm (use 'log base number')")`,
			` }`,
		}, "\n")
		result, err := ApplyUnifiedDiff(sourceCode, diffText)
		if err != nil {
			t.Fatal(err)
		}
		expected := []core.DiffLine{
			udl("same", `func main() {`),
			udl("same", `    scanner := bufio.NewScanner(os.Stdin)`),
			udl("same", `    fmt.Println("Calculator started! Available operations:")`),
			udl("same", `    fmt.Println("  +  : Addition")`),
			udl("same", `    fmt.Println("  -  : Subtraction")`),
			udl("same", `    fmt.Println("  *  : Multiplication")`),
			udl("same", `    fmt.Println("  /  : Division")`),
			udl("same", `    fmt.Println("  ^  : Power")`),
			udl("same", `    fmt.Println("  √  : Square root (use only one number)")`),
			udl("new", `    fmt.Println("  log: Logarithm (use 'log base number')")`),
			udl("same", `}`),
			udl("same", `// End of file`),
		}
		assertUnifiedDiff(t, result, expected)
	})

	t.Run("should correctly apply multiple insertions and deletions", func(t *testing.T) {
		sourceCode := strings.Join([]string{
			`package main`,
			``,
			`import "fmt"`,
			``,
			`func main() {`,
			`  fmt.Println("Hello")`,
			`  fmt.Println("World")`,
			`}`,
		}, "\n")
		diffText := strings.Join([]string{
			"--- original.go",
			"+++ updated.go",
			"@@ -1,8 +1,11 @@",
			` package main`,
			` `,
			`-import "fmt"`,
			`+import (`,
			`+  "fmt"`,
			`+  "time"`,
			`+)`,
			` `,
			` func main() {`,
			`-  fmt.Println("Hello")`,
			`+  fmt.Printf("The time is: %v\n", time.Now())`,
			`-  fmt.Println("World")`,
			`+  fmt.Println("Goodbye!")`,
			` }`,
		}, "\n")
		result, err := ApplyUnifiedDiff(sourceCode, diffText)
		if err != nil {
			t.Fatal(err)
		}
		expected := []core.DiffLine{
			udl("same", "package main"),
			udl("same", ""),
			udl("old", `import "fmt"`),
			udl("new", "import ("),
			udl("new", `  "fmt"`),
			udl("new", `  "time"`),
			udl("new", ")"),
			udl("same", ""),
			udl("same", "func main() {"),
			udl("old", `  fmt.Println("Hello")`),
			udl("new", `  fmt.Printf("The time is: %v\n", time.Now())`),
			udl("old", `  fmt.Println("World")`),
			udl("new", `  fmt.Println("Goodbye!")`),
			udl("same", "}"),
		}
		assertUnifiedDiff(t, result, expected)
	})

	t.Run("should correctly apply multiple diff blocks", func(t *testing.T) {
		sourceCode := strings.Join([]string{
			"package main",
			"import (",
			"\t\"bufio\"",
			"\t\"fmt\"",
			"\t\"math\"",
			"\t\"os\"",
			"\t\"strconv\"",
			"\t\"strings\"",
			"\t\"testing\"",
			")",
			"func main() {",
			"\tscanner := bufio.NewScanner(os.Stdin)",
			"\tfmt.Println(\"Calculator started! Available operations:\")",
			"\tfmt.Println(\"  +  : Addition\")",
			"\tfmt.Println(\"  -  : Subtraction\")",
			"\tfmt.Println(\"  *  : Multiplication\")",
			"\tfmt.Println(\"  /  : Division\")",
			"\tfmt.Println(\"  ^  : Power\")",
			"\tfmt.Println(\"  √  : Square root (use only one number)\")",
			"\tfor {",
			"\t\tfmt.Print(\"Enter calculation (e.g., 5 + 3 or √ 16) or 'q' to quit: \")",
			"\t\tscanner.Scan()",
			"\t\tinput := scanner.Text()",
			"\t\tif strings.ToLower(input) == \"q\" {",
			"\t\t\tfmt.Println(\"Goodbye!\")",
			"\t\t\tbreak",
			"\t\t}",
			"\t\tresult, err := calculate(input)",
			"\t\tif err != nil {",
			"\t\t\tfmt.Printf(\"Error: %v" + "\n" + "\", err)",
			"\t\t\tcontinue",
			"\t\t}",
			"\t\tfmt.Printf(\"Result: %v" + "\n" + "\", result)",
			"\t}",
			"}",
			"func calculate(input string) (float64, error) {",
			"\tparts := strings.Fields(input)",
			"\tif len(parts) < 2 {",
			"\t\treturn 0, fmt.Errorf(\"invalid input format: please use 'number operator number' or '√ number'\")",
			"\t}",
			"\tif parts[0] == \"√\" {",
			"\t\tif len(parts) != 2 {",
			"\t\t\treturn 0, fmt.Errorf(\"square root operation requires exactly one number\")",
			"\t\t}",
			"\t\tnum, err := strconv.ParseFloat(parts[1], 64)",
			"\t\tif err != nil {",
			"\t\t\treturn 0, fmt.Errorf(\"invalid number for square root: %v\", err)",
			"\t\t}",
			"\t\tif num < 0 {",
			"\t\t\treturn 0, fmt.Errorf(\"cannot calculate square root of a negative number\")",
			"\t\t}",
			"\t\treturn math.Sqrt(num), nil",
			"\t}",
			"\tif len(parts) != 3 {",
			"\t\treturn 0, fmt.Errorf(\"invalid input format: please use 'number operator number'\")",
			"\t}",
			"\tnum1, err := strconv.ParseFloat(parts[0], 64)",
			"\tif err != nil {",
			"\t\treturn 0, fmt.Errorf(\"invalid first number: %v\", err)",
			"\t}",
			"\toperator := parts[1]",
			"\tnum2, err := strconv.ParseFloat(parts[2], 64)",
			"\tif err != nil {",
			"\t\treturn 0, fmt.Errorf(\"invalid second number: %v\", err)",
			"\t}",
			"\tswitch operator {",
			"\tcase \"+\":",
			"\t\treturn num1 + num2, nil",
			"\tcase \"-\":",
			"\t\treturn num1 - num2, nil",
			"\tcase \"*\":",
			"\t\treturn num1 * num2, nil",
			"\tcase \"/\":",
			"\t\tif num2 == 0 {",
			"\t\t\treturn 0, fmt.Errorf(\"division by zero is not allowed\")",
			"\t\t}",
			"\t\treturn num1 / num2, nil",
			"\tcase \"^\":",
			"\t\treturn math.Pow(num1, num2), nil",
			"\tdefault:",
			"\t\treturn 0, fmt.Errorf(\"invalid operator: must be +, -, *, /, ^, or √\")",
			"\t}",
			"}",
			"func TestCalculate(t *testing.T) {",
			"\ttests := []struct {",
			"\t\tinput    string",
			"\t\texpected float64",
			"\t\thasError bool",
			"\t}{",
			"\t\t{\"2 + 3\", 5, false},",
			"\t\t{\"10 - 5\", 5, false},",
			"\t\t{\"4 * 3\", 12, false},",
			"\t\t{\"15 / 3\", 5, false},",
			"\t\t{\"2 ^ 3\", 8, false},",
			"\t\t{\"√ 16\", 4, false},",
			"\t\t{\"2 + a\", 0, true},",
			"\t\t{\"15 / 0\", 0, true},",
			"\t\t{\"√ -4\", 0, true},",
			"\t\t{\"3 $ 4\", 0, true},",
			"\t\t{\"\", 0, true},",
			"\t\t{\"1\", 0, true},",
			"\t\t{\"1 +\", 0, true},",
			"\t\t{\"+ 1\", 0, true},",
			"\t\t{\"√ 2 3\", 0, true},",
			"\t}",
			"\tfor _, test := range tests {",
			"\t\tresult, err := calculate(test.input)",
			"\t\tif test.hasError && err == nil {",
			"\t\t\tt.Errorf(\"Expected error for input '%s', but got none\", test.input)",
			"\t\t\tcontinue",
			"\t\t}",
			"\t\tif !test.hasError && err != nil {",
			"\t\t\tt.Errorf(\"Unexpected error for input '%s': %v\", test.input, err)",
			"\t\t\tcontinue",
			"\t\t}",
			"\t\tif !test.hasError && result != test.expected {",
			"\t\t\tt.Errorf(\"For input '%s': expected %f, but got %f\", test.input, test.expected, result)",
			"\t\t}",
			"\t}",
			"}",
			"func TestSpecialCases(t *testing.T) {",
			"\tresult, err := calculate(\"2.5 + 2.5\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for floating point addition: %v\", err)",
			"\t}",
			"\tif result != 5.0 {",
			"\t\tt.Errorf(\"Floating point addition failed: expected 5.0, got %f\", result)",
			"\t}",
			"\tresult, err = calculate(\"2.5 ^ 2\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for power operation: %v\", err)",
			"\t}",
			"\texpected := 6.25",
			"\tif math.Abs(result-expected) > 0.0001 {",
			"\t\tt.Errorf(\"Power operation failed: expected %f, got %f\", expected, result)",
			"\t}",
			"\tresult, err = calculate(\"√ 2\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for square root: %v\", err)",
			"\t}",
			"\texpected = math.Sqrt(2)",
			"\tif math.Abs(result-expected) > 0.0001 {",
			"\t\tt.Errorf(\"Square root operation failed: expected %f, got %f\", expected, result)",
			"\t}",
			"}",
			"func TestLargeNumbers(t *testing.T) {",
			"\tresult, err := calculate(\"1000000000 + 1000000000\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for adding large numbers: %v\", err)",
			"\t}",
			"\tif result != 2000000000 {",
			"\t\tt.Errorf(\"Adding large numbers failed: expected 2000000000, got %f\", result)",
			"\t}",
			"\tresult, err = calculate(\"1000000 * 1000000\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for multiplying large numbers: %v\", err)",
			"\t}",
			"\tif result != 1000000000000 {",
			"\t\tt.Errorf(\"Multiplying large numbers failed: expected 1000000000000, got %f\", result)",
			"\t}",
			"\tresult, err = calculate(\"2 ^ 30\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for large exponent operation: %v\", err)",
			"\t}",
			"\texpected := math.Pow(2, 30)",
			"\tif result != expected {",
			"\t\tt.Errorf(\"Power operation with large exponent failed: expected %f, got %f\", expected, result)",
			"\t}",
			"\tresult, err = calculate(\"1000000000000 / 1000000\")",
			"\tif err != nil {",
			"\t\tt.Errorf(\"Unexpected error for dividing large numbers: %v\", err)",
			"\t}",
			"\tif result != 1000000 {",
			"\t\tt.Errorf(\"Dividing large numbers failed: expected 1000000, got %f\", result)",
			"\t}",
			"}",
		}, "\n")

		diffText := strings.Join([]string{
			"--- original.go",
			"+++ updated.go",
			"@@ -30,6 +30,7 @@",
			`   fmt.Println("  /  : Division")`,
			` 	 fmt.Println("  ^  : Power")`,
			` 	 fmt.Println("  √  : Square root (use only one number)")`,
			`+  fmt.Println("  log: Logarithm (use 'log base number')")`,
			`+  fmt.Println("       Base must be > 0 and != 1, number must be > 0")`,
			`   for {`,
			`	   fmt.Print("Enter calculation (e.g., 5 + 3 or √ 16) or 'q' to quit: ")`,
			"@@ -73,6 +74,8 @@",
			` 	   }`,
			` 	   return math.Sqrt(num), nil`,
			` 	 }`,
			`+	`,
			`+	// Handle logarithmic operations`,
			`+	if parts[0] == "log" {`,
			`+		if len(parts) != 3 {`,
			`+			return 0, fmt.Errorf("logarithm operation requires exactly two arguments: 'log base number'")`,
			`+		}`,
			`+		base, err := strconv.ParseFloat(parts[1], 64)`,
			`+		if err != nil || base <= 0 || base == 1 {`,
			`+			return 0, fmt.Errorf("invalid base for logarithm: must be > 0 and != 1")`,
			`+		}`,
			`+		num, err := strconv.ParseFloat(parts[2], 64)`,
			`+		if err != nil || num <= 0 {`,
			`+			return 0, fmt.Errorf("invalid number for logarithm: must be > 0")`,
			`+		}`,
			`+		return math.Log(num) / math.Log(base), nil`,
			`+	}`,
			`+`,
			` 	if len(parts) != 3 {`,
			` 		return 0, fmt.Errorf("invalid input format: please use 'number operator number'")`,
			"@@ -155,6 +158,15 @@",
			` 		}`,
			` 	}`,
			` }`,
			`+`,
			`+func TestLogarithmicCases(t *testing.T) {`,
			`+	tests := []struct {`,
			`+		input    string`,
			`+		expected float64`,
			`+		hasError bool`,
			`+	}{`,
			`+		{"log 2 8", 3, false},`,
			`+		{"log 10 100", 2, false},`,
			`+		{"log 10 -5", 0, true},`,
			`+		{"log 1 100", 0, true},`,
			`+		{"log 0.5 0.25", 2, false},`,
			`+	}`,
		}, "\n")

		result, err := ApplyUnifiedDiff(sourceCode, diffText)
		if err != nil {
			t.Fatal(err)
		}
		if result[0].Line != "package main" {
			t.Fatalf("result[0] = %#v", result[0])
		}
		// 1st block
		if result[18].Line != "\tfmt.Println(\"  √  : Square root (use only one number)\")" {
			t.Fatalf("result[18] = %#v", result[18])
		}
		if result[19].Line != "  fmt.Println(\"  log: Logarithm (use 'log base number')\")" {
			t.Fatalf("result[19] = %#v", result[19])
		}
		if result[20].Line != "  fmt.Println(\"       Base must be > 0 and != 1, number must be > 0\")" {
			t.Fatalf("result[20] = %#v", result[20])
		}
		// 2nd block
		if result[56] != udl("same", "\t}") {
			t.Fatalf("result[56] = %#v", result[56])
		}
		if result[57] != udl("new", "\t") {
			t.Fatalf("result[57] = %#v", result[57])
		}
		if result[58] != udl("new", "\t// Handle logarithmic operations") {
			t.Fatalf("result[58] = %#v", result[58])
		}
		if result[73] != udl("new", "") {
			t.Fatalf("result[73] = %#v", result[73])
		}
		if result[74] != udl("same", "\tif len(parts) != 3 {") {
			t.Fatalf("result[74] = %#v", result[74])
		}
		// 3rd block
		if result[140] != udl("same", "}") {
			t.Fatalf("result[140] = %#v", result[140])
		}
		if result[141] != udl("new", "") {
			t.Fatalf("result[141] = %#v", result[141])
		}
		if result[142] != udl("new", "func TestLogarithmicCases(t *testing.T) {") {
			t.Fatalf("result[142] = %#v", result[142])
		}
		if result[153] != udl("new", "\t}") {
			t.Fatalf("result[153] = %#v", result[153])
		}
		if result[154] != udl("same", "func TestSpecialCases(t *testing.T) {") {
			t.Fatalf("result[154] = %#v", result[154])
		}
	})

	t.Run("should throw error when hunk cannot be matched to source", func(t *testing.T) {
		sourceCode := "line1\nline2 \nline3"
		diffText := strings.Join([]string{
			"--- a.txt",
			"+++ b.txt",
			"@@ -1,3 +1,4 @@",
			"missing1",
			"-missing2",
			"+newline2",
			"missing3",
		}, "\n")
		_, err := ApplyUnifiedDiff(sourceCode, diffText)
		if err == nil || err.Error() != "Hunk could not be applied cleanly to source code." {
			t.Fatalf("err = %v", err)
		}
	})
}
