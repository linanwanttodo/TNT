// 文件用途：子代理结构化输出契约（schema 校验、strict/permissive、重试与判定复用）的测试。
package subagent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/evidence"
)

const summarySchema = `{"type":"object","required":["summary"],"properties":{"summary":{"type":"string"},"verdict":{"type":"string","enum":["pass","fail","partial"]}},"additionalProperties":false}`

func TestParseStructuredOutputAcceptsMatchingJSON(t *testing.T) {
	report := "Worked on the parser.\n```json\n{\"summary\": \"guard added\", \"verdict\": \"pass\"}\n```\nDone."
	output := ParseStructuredOutput(report, json.RawMessage(summarySchema), SchemaModeStrict)
	if !output.Valid {
		t.Fatalf("应通过校验: %+v", output)
	}
	object, ok := output.Value.(map[string]any)
	if !ok || object["summary"] != "guard added" {
		t.Fatalf("value = %#v", output.Value)
	}
	if output.Raw != report {
		t.Fatalf("Raw 应保留原文")
	}
}

func TestParseStructuredOutputRejectsSchemaViolations(t *testing.T) {
	t.Run("missing required property", func(t *testing.T) {
		output := ParseStructuredOutput(`{"verdict":"pass"}`, json.RawMessage(summarySchema), SchemaModeStrict)
		if output.Valid || !strings.Contains(output.Error, "summary") {
			t.Fatalf("output = %+v", output)
		}
	})
	t.Run("wrong type", func(t *testing.T) {
		output := ParseStructuredOutput(`{"summary": 42}`, json.RawMessage(summarySchema), SchemaModeStrict)
		if output.Valid || !strings.Contains(output.Error, "expected type") {
			t.Fatalf("output = %+v", output)
		}
	})
	t.Run("enum mismatch and extra property", func(t *testing.T) {
		output := ParseStructuredOutput(`{"summary":"ok","verdict":"maybe","extra":1}`, json.RawMessage(summarySchema), SchemaModeStrict)
		if output.Valid || !strings.Contains(output.Error, "enum") || !strings.Contains(output.Error, "extra") {
			t.Fatalf("output = %+v", output)
		}
	})
	t.Run("no JSON in report", func(t *testing.T) {
		output := ParseStructuredOutput("only prose", json.RawMessage(summarySchema), SchemaModeStrict)
		if output.Valid || output.Error == "" {
			t.Fatalf("output = %+v", output)
		}
	})
}

func TestStructuredOutputModeHandling(t *testing.T) {
	report := `{"verdict":"pass"}`
	strict := ParseStructuredOutput(report, json.RawMessage(summarySchema), SchemaModeStrict)
	if !strict.StrictFailure() {
		t.Fatalf("strict 不合规应算失败: %+v", strict)
	}
	permissive := ParseStructuredOutput(report, json.RawMessage(summarySchema), SchemaModePermissive)
	if permissive.StrictFailure() {
		t.Fatalf("permissive 不合规只告警: %+v", permissive)
	}
	if permissive.Raw != report || permissive.Error == "" {
		t.Fatalf("permissive 应保留原文与告警: %+v", permissive)
	}
	if EffectiveSchemaMode("") != SchemaModeStrict {
		t.Fatal("空模式应按 strict 处理")
	}
}

func TestStructuredVerdictReadsVerdictField(t *testing.T) {
	output := ParseStructuredOutput(`{"summary":"ok","verdict":"partial"}`, json.RawMessage(summarySchema), SchemaModeStrict)
	verdict, ok := StructuredVerdict(output)
	if !ok || verdict != VerdictPartial {
		t.Fatalf("verdict=%v ok=%v", verdict, ok)
	}
	if _, ok := StructuredVerdict(StructuredOutput{Value: map[string]any{"summary": "ok"}}); ok {
		t.Fatal("没有 verdict 字段时不应给出判定")
	}
}

func TestFormatSubagentToolResultCarriesStructuredOutput(t *testing.T) {
	valid := ParseStructuredOutput(`{"summary":"ok"}`, json.RawMessage(summarySchema), SchemaModeStrict)
	formatted := FormatSubagentToolResult(SubagentToolResultShape{Success: true, Response: "raw", Structured: &valid})
	for _, want := range []string{`<structured_output>{"summary":"ok"}</structured_output>`, "structured_output: valid"} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("输出缺少 %q:\n%s", want, formatted)
		}
	}
	invalid := ParseStructuredOutput(`{"verdict":"pass"}`, json.RawMessage(summarySchema), SchemaModePermissive)
	warned := FormatSubagentToolResult(SubagentToolResultShape{Success: true, Response: "raw", Structured: &invalid})
	if !strings.Contains(warned, "[structured output warning]") || !strings.Contains(warned, "structured_output: invalid") {
		t.Fatalf("permissive 应带告警:\n%s", warned)
	}
}

func TestExecuteSubAgentStructuredOutputRetriesThenSucceeds(t *testing.T) {
	installTestExecutorHarness(t)
	calls := 0
	RunAgentTurnHook = func(ctx context.Context, request AgentTurnRequest) error {
		calls++
		if calls == 1 {
			request.ChatHistory.AddAssistantMessage("I fixed it, no JSON here", nil, nil, "")
			return nil
		}
		request.ChatHistory.AddAssistantMessage(`{"summary":"guard added","verdict":"pass"}`, nil, nil, "")
		return nil
	}
	result := ExecuteSubAgent(context.Background(), SubAgentExecutionOptions{
		Agent:           testAgentState("implementer"),
		Prompt:          "add the guard",
		ParentSessionID: "parent",
		ParentContext:   testParentContext("parent"),
		AbortContext:    context.Background(),
		OutputSchema:    json.RawMessage(summarySchema),
	})
	if result == nil || !result.Success {
		t.Fatalf("result = %+v", result)
	}
	if calls != 2 {
		t.Fatalf("strict 失败应重试一次，calls = %d", calls)
	}
	if result.Structured == nil || !result.Structured.Valid {
		t.Fatalf("structured = %+v", result.Structured)
	}
	if result.Verdict == nil || *result.Verdict != VerdictPass {
		t.Fatalf("structured verdict = %v", result.Verdict)
	}
}

func TestExecuteSubAgentStrictSchemaFailureAfterRetry(t *testing.T) {
	installTestExecutorHarness(t)
	calls := 0
	RunAgentTurnHook = func(ctx context.Context, request AgentTurnRequest) error {
		calls++
		request.ChatHistory.AddAssistantMessage("still not json", nil, nil, "")
		return nil
	}
	result := ExecuteSubAgent(context.Background(), SubAgentExecutionOptions{
		Agent:           testAgentState("implementer"),
		Prompt:          "add the guard",
		ParentSessionID: "parent",
		ParentContext:   testParentContext("parent"),
		AbortContext:    context.Background(),
		OutputSchema:    json.RawMessage(summarySchema),
		SchemaMode:      SchemaModeStrict,
	})
	if result == nil || result.Success {
		t.Fatalf("strict 不合规应失败: %+v", result)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if !strings.Contains(result.Error, "does not match the required schema") {
		t.Fatalf("error = %q", result.Error)
	}
	if result.Structured == nil || result.Structured.Valid {
		t.Fatalf("structured = %+v", result.Structured)
	}
}

func TestExecuteSubAgentPermissiveSchemaKeepsRawReport(t *testing.T) {
	installTestExecutorHarness(t)
	calls := 0
	RunAgentTurnHook = func(ctx context.Context, request AgentTurnRequest) error {
		calls++
		request.ChatHistory.AddAssistantMessage("the raw report without json", nil, nil, "")
		return nil
	}
	result := ExecuteSubAgent(context.Background(), SubAgentExecutionOptions{
		Agent:           testAgentState("implementer"),
		Prompt:          "add the guard",
		ParentSessionID: "parent",
		ParentContext:   testParentContext("parent"),
		AbortContext:    context.Background(),
		OutputSchema:    json.RawMessage(summarySchema),
		SchemaMode:      SchemaModePermissive,
	})
	if result == nil || !result.Success {
		t.Fatalf("permissive 应保留结果: %+v", result)
	}
	if calls != 1 {
		t.Fatalf("permissive 不重试，calls = %d", calls)
	}
	if result.Response != "the raw report without json" {
		t.Fatalf("response = %q", result.Response)
	}
	if result.Structured == nil || result.Structured.Valid || result.Structured.Mode != SchemaModePermissive {
		t.Fatalf("structured = %+v", result.Structured)
	}
}

func TestAdjudicateClaimedVerdictReusesEvidenceLedger(t *testing.T) {
	ledger := evidence.NewLedger()
	ledger.Record(evidence.Receipt{ToolName: "Bash", Success: false, Command: "go test ./...", Verification: evidence.VerificationFailed})
	out := AdjudicateClaimedVerdict(VerdictPass, ledger)
	if out.Verdict != VerdictFail || !out.FalseCompletion {
		t.Fatalf("结构化 verdict 也要经宿主回执复核: %+v", out)
	}
}
