// 评审报告（文本/JSON）渲染的 parity 测试。
// 来源：extensions/cli/src/commands/review/renderReport.test.ts
package review

import (
	"encoding/json"
	"strings"
	"testing"
)

func reviewedResult(output string) ReviewResult {
	return ReviewResult{
		Agent:    "team/style",
		Name:     "Style review",
		Status:   "fail",
		Patch:    "",
		Output:   output,
		Duration: 1,
	}
}

func TestTextReportWithStructuredFindings(t *testing.T) {
	options := RenderOptions{Format: "text"}

	t.Run("lists them worst first, naming the place to look", func(t *testing.T) {
		text := RenderReport([]ReviewResult{reviewedResult(strings.Join([]string{
			"prose intro",
			"<tnt-findings>",
			"low|src/b.ts|minor naming",
			"high|src/a.ts:42|the lock is never released",
			"</tnt-findings>",
			"prose tail",
		}, "\n"))}, options)
		if !strings.Contains(text, "src/a.ts:42") {
			t.Fatalf("text missing src/a.ts:42:\n%s", text)
		}
		if !strings.Contains(text, "the lock is never released") {
			t.Fatalf("text missing message:\n%s", text)
		}
		if strings.Index(text, "src/a.ts:42") >= strings.Index(text, "minor naming") {
			t.Fatalf("high finding should come before low:\n%s", text)
		}
	})

	t.Run("shows the block to the reader instead of the markup", func(t *testing.T) {
		text := RenderReport([]ReviewResult{reviewedResult("<tnt-findings>\nhigh|src/a.ts:1|first\n</tnt-findings>")}, options)
		if strings.Contains(text, "<tnt-findings>") {
			t.Fatalf("text still contains markup:\n%s", text)
		}
	})

	t.Run("keeps the prose when a reviewer wrote no block", func(t *testing.T) {
		text := RenderReport([]ReviewResult{reviewedResult("Two things I would change, in the order I noticed them.")}, options)
		if !strings.Contains(text, "in the order I noticed them") {
			t.Fatalf("text missing prose:\n%s", text)
		}
		if strings.Contains(text, "src/") {
			t.Fatalf("text unexpectedly contains src/:\n%s", text)
		}
	})

	t.Run("still shows a line the reader needs even if it was not a finding", func(t *testing.T) {
		text := RenderReport([]ReviewResult{reviewedResult(strings.Join([]string{
			"<tnt-findings>",
			"high|src/a.ts:1|real one",
			"this was not a finding",
			"</tnt-findings>",
		}, "\n"))}, options)
		if !strings.Contains(text, "real one") || !strings.Contains(text, "this was not a finding") {
			t.Fatalf("text missing expected lines:\n%s", text)
		}
	})
}

func TestJSONReportWithStructuredFindings(t *testing.T) {
	options := RenderOptions{Format: "json"}

	t.Run("carries them as data, worst first, and keeps the raw text", func(t *testing.T) {
		raw := RenderReport([]ReviewResult{reviewedResult(strings.Join([]string{
			"<tnt-findings>",
			"low|src/b.ts|minor",
			"critical|src/a.ts:7|deletes user data",
			"</tnt-findings>",
		}, "\n"))}, options)
		var parsed map[string]any
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			t.Fatalf("json: %v\n%s", err, raw)
		}
		reviews := parsed["reviews"].([]any)
		review := reviews[0].(map[string]any)
		findings := review["findings"].([]any)
		if len(findings) != 2 {
			t.Fatalf("findings = %#v", findings)
		}
		first := findings[0].(map[string]any)
		if first["severity"] != "critical" || first["file"] != "src/a.ts" || first["line"] != float64(7) || first["message"] != "deletes user data" {
			t.Fatalf("first finding = %#v", first)
		}
		second := findings[1].(map[string]any)
		if second["severity"] != "low" || second["file"] != "src/b.ts" || second["message"] != "minor" {
			t.Fatalf("second finding = %#v", second)
		}
		if _, hasLine := second["line"]; hasLine {
			t.Fatalf("low finding should have no line: %#v", second)
		}
		output, _ := review["output"].(string)
		if !strings.Contains(output, "<tnt-findings>") {
			t.Fatalf("output was rewritten: %q", output)
		}
	})

	t.Run("says nothing about findings a reviewer did not write", func(t *testing.T) {
		raw := RenderReport([]ReviewResult{reviewedResult("prose only")}, options)
		var parsed map[string]any
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			t.Fatalf("json: %v", err)
		}
		review := parsed["reviews"].([]any)[0].(map[string]any)
		if _, ok := review["findings"]; ok {
			t.Fatalf("findings present without a block: %#v", review["findings"])
		}
	})
}
