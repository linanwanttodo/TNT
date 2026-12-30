// grep 搜索结果格式化的 parity 测试。
// 来源：core/util/grepSearch.vitest.ts
package util

import (
	"strings"
	"testing"
)

const sampleGrepOutput = `./program.cs
        Console.WriteLine("Hello World!");
        Calculator calc = new Calculator();
        calc.Add(5).Subtract(3);
        Console.WriteLine("Result: " + calc.GetResult());
    }
--
        }

        public Calculator Subtract(double number)
        {
            result -= number;

./test.kt
    }

    fun subtract(number: Double): Test {
        result -= number
        return this

./test.php
    }

    public function subtract($number) {
        $this->result -= $number;
        return $this;
--

$calc = new Calculator();
$calc->add(10)->subtract(5);
echo "Result: " . $calc->getResult() . "\n";


./Calculator.java
    }

    public Calculator subtract(double number) {
        result -= number;
        return this;
--
    public static void main(String[] args) {
        Calculator calc = new Calculator();
        calc.add(10).subtract(5);
        System.out.println("Result: " + calc.getResult());
    }

./calculator_test/Calculator.java
    }

    public int subtract(int a, int b) {
        return a - b;
    }

./test.rb
  end

  def subtract(number)
    @result -= number
    self
--

calc = Calculator.new
calc.add(5).subtract(3)
puts "Result: #{calc.get_result}"

./test.js
    return this;
  }
  subtract(number) {
    return this;
  }

./test.py
        return self

    def subtract(self, number):
        self.result -= number
        return self

./test.ts
  }

  subtract(number: number): Calculator {
    this.result -= number;
    return this;`

func TestFormatGrepSearchResultsFormatsCorrectly(t *testing.T) {
	result := FormatGrepSearchResults(sampleGrepOutput, 0)
	if result.NumResults != 13 {
		t.Fatalf("numResults = %d, want 13", result.NumResults)
	}
	if result.Truncated {
		t.Fatal("truncated = true, want false")
	}
	for _, expected := range []string{
		"./program.cs",
		"./test.kt",
		"./test.php",
		"./Calculator.java",
		`Console.WriteLine("Hello World!");`,
		"fun subtract(number: Double): Test {",
		"public function subtract($number) {",
		"public Calculator subtract(double number) {",
	} {
		if !strings.Contains(result.Formatted, expected) {
			t.Errorf("formatted missing %q", expected)
		}
	}
}

func TestFormatGrepSearchResultsHandlesEmptyInput(t *testing.T) {
	result := FormatGrepSearchResults("", 0)
	if result.NumResults != 0 || result.Truncated || result.Formatted != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestFormatGrepSearchResultsSkipsPathOnlyResults(t *testing.T) {
	input := "./empty-file.ts\n./another-empty.js\n./has-content.ts\n searchMatch"
	result := FormatGrepSearchResults(input, 0)
	if result.NumResults != 3 {
		t.Fatalf("numResults = %d, want 3", result.NumResults)
	}
	if result.Formatted != "./has-content.ts\n  searchMatch" {
		t.Fatalf("formatted = %q", result.Formatted)
	}
}

func TestFormatGrepSearchResultsTruncates(t *testing.T) {
	result := FormatGrepSearchResults(sampleGrepOutput, 50)
	if !result.Truncated {
		t.Fatal("truncated = false, want true")
	}
	if len([]rune(result.Formatted)) != 50 {
		t.Fatalf("len(formatted) = %d, want 50", len([]rune(result.Formatted)))
	}
}

func TestFormatGrepSearchResultsNormalizesIndentation(t *testing.T) {
	input := "./file.ts\n    function test() {\n      const x = 1;\n        console.log(x);\n    }"
	result := FormatGrepSearchResults(input, 0)
	for _, expected := range []string{
		"./file.ts",
		"  function test() {",
		"    const x = 1;",
		"      console.log(x);",
		"  }",
	} {
		if !strings.Contains(result.Formatted, expected) {
			t.Errorf("formatted missing %q; got %q", expected, result.Formatted)
		}
	}
}

func TestFormatGrepSearchResultsSkipsLeadingSingleCharLine(t *testing.T) {
	input := "./file.ts\n \nfunction test() {\n  console.log(\"test\");\n}"
	result := FormatGrepSearchResults(input, 0)
	if !strings.Contains(result.Formatted, "./file.ts") {
		t.Error("formatted missing ./file.ts")
	}
	if strings.Contains(result.Formatted, "\n \n") {
		t.Error("formatted should skip single space line")
	}
	if !strings.Contains(result.Formatted, "function test() {") {
		t.Error("formatted missing function test")
	}
}

func TestFormatGrepSearchResultsProcessesSeparatorLines(t *testing.T) {
	input := "./file1.ts\nfunction one() {\n  return 1;\n}\n--\nfunction two() {\n  return 2;\n}\n\n./file2.ts\nclass Test {\n  method() {}\n}"
	result := FormatGrepSearchResults(input, 0)
	if result.NumResults != 3 {
		t.Fatalf("numResults = %d, want 3", result.NumResults)
	}
	for _, expected := range []string{"./file1.ts", "--", "function two() {", "./file2.ts"} {
		if !strings.Contains(result.Formatted, expected) {
			t.Errorf("formatted missing %q", expected)
		}
	}
}

func TestFormatGrepSearchResultsIncreasesIndentation(t *testing.T) {
	input := "./minimal-indent.ts\nfunction test() {\n singleSpaceIndent();\n}"
	result := FormatGrepSearchResults(input, 0)
	for _, expected := range []string{"  function test() {", "   singleSpaceIndent();", "  }"} {
		if !strings.Contains(result.Formatted, expected) {
			t.Errorf("formatted missing %q; got %q", expected, result.Formatted)
		}
	}
}

func TestFormatGrepSearchResultsDecreasesIndentation(t *testing.T) {
	input := "./excessive-indent.ts\n      function test() {\n        tooMuchIndent();\n      }"
	result := FormatGrepSearchResults(input, 0)
	for _, expected := range []string{"  function test() {", "    tooMuchIndent();", "  }"} {
		if !strings.Contains(result.Formatted, expected) {
			t.Errorf("formatted missing %q; got %q", expected, result.Formatted)
		}
	}
}
