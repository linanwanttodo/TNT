// findings 解析与排序的 parity 测试。
// 来源：extensions/cli/src/commands/review/findings.test.ts
package review

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func findingsBlock(lines string) string {
	return "I looked at the diff.\n\n<tnt-findings>\n" + lines + "\n</tnt-findings>\n\nSome closing words."
}

func intPtr(v int) *int { return &v }

func TestParseFindings(t *testing.T) {
	t.Run("reads a well formed block", func(t *testing.T) {
		parsed := ParseFindings(findingsBlock("high|src/a.ts:42|The lock is not released on the error path"))
		if parsed == nil {
			t.Fatal("parsed = nil")
		}
		want := []Finding{{
			Severity: SeverityHigh,
			File:     "src/a.ts",
			Line:     intPtr(42),
			Message:  "The lock is not released on the error path",
		}}
		if !reflect.DeepEqual(parsed.Findings, want) {
			t.Fatalf("findings = %#v", parsed.Findings)
		}
		if len(parsed.Unread) != 0 {
			t.Fatalf("unread = %#v", parsed.Unread)
		}
	})

	t.Run("leaves the line out when the reviewer only names a file", func(t *testing.T) {
		parsed := ParseFindings(findingsBlock("low|src/b.ts|Consider a name that says what it holds"))
		if len(parsed.Findings) != 1 {
			t.Fatalf("findings = %#v", parsed.Findings)
		}
		if parsed.Findings[0].Line != nil {
			t.Fatalf("line = %v, want nil", *parsed.Findings[0].Line)
		}
		if parsed.Findings[0].File != "src/b.ts" {
			t.Fatalf("file = %q", parsed.Findings[0].File)
		}
	})

	t.Run("gives nothing when the reviewer wrote no block", func(t *testing.T) {
		if got := ParseFindings("Two things to fix, listed in prose."); got != nil {
			t.Fatalf("parsed = %#v, want nil", got)
		}
	})

	t.Run("keeps the lines it can read and reports what it could not", func(t *testing.T) {
		parsed := ParseFindings(findingsBlock(strings.Join([]string{
			"critical|src/c.ts:7|Deletes the user's data",
			"this line was not a finding",
			"enormous|src/d.ts:1|An severity the order does not know",
		}, "\n")))
		if len(parsed.Findings) != 1 {
			t.Fatalf("findings = %#v", parsed.Findings)
		}
		want := []string{
			"this line was not a finding",
			"enormous|src/d.ts:1|An severity the order does not know",
		}
		if !reflect.DeepEqual(parsed.Unread, want) {
			t.Fatalf("unread = %#v", parsed.Unread)
		}
	})

	t.Run("returns nothing for an empty block rather than a fake success", func(t *testing.T) {
		parsed := ParseFindings(findingsBlock(""))
		if parsed == nil || len(parsed.Findings) != 0 {
			t.Fatalf("parsed = %#v", parsed)
		}
	})
}

func TestOrderFindings(t *testing.T) {
	t.Run("puts the worst first and breaks ties by file and line", func(t *testing.T) {
		ordered := OrderFindings([]Finding{
			{Severity: SeverityMedium, File: "src/z.ts", Message: "m"},
			{Severity: SeverityLow, File: "src/a.ts", Message: "l"},
			{Severity: SeverityMedium, File: "src/a.ts", Line: intPtr(9), Message: "m2"},
			{Severity: SeverityHigh, File: "src/a.ts", Message: "h"},
			{Severity: SeverityMedium, File: "src/a.ts", Line: intPtr(3), Message: "m3"},
		})
		got := make([]string, 0, len(ordered))
		for _, f := range ordered {
			line := "-"
			if f.Line != nil {
				line = itoaTest(*f.Line)
			}
			got = append(got, string(f.Severity)+":"+line)
		}
		want := []string{"high:-", "medium:3", "medium:9", "medium:-", "low:-"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("ordered = %#v", got)
		}
	})

	t.Run("does not change what a finding says", func(t *testing.T) {
		findings := []Finding{{Severity: SeverityLow, File: "src/a.ts", Message: "keep me"}}
		if got := OrderFindings(findings)[0].Message; got != "keep me" {
			t.Fatalf("message = %q", got)
		}
	})
}

func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func TestFindingsContract(t *testing.T) {
	t.Run("names the tags and every severity", func(t *testing.T) {
		if !strings.Contains(FINDINGS_CONTRACT, "<tnt-findings>") {
			t.Fatal("contract missing <tnt-findings>")
		}
		for _, severity := range []string{"critical", "high", "medium", "low"} {
			if !strings.Contains(FINDINGS_CONTRACT, severity) {
				t.Fatalf("contract missing severity %s", severity)
			}
		}
	})

	t.Run("is actually sent to the reviewer", func(t *testing.T) {
		source, err := os.ReadFile("review_worker.go")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(source), "FINDINGS_CONTRACT") {
			t.Fatal("review_worker.go does not reference FINDINGS_CONTRACT")
		}
	})
}
