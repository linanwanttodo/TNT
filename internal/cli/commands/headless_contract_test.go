// 无头机读契约测试：拒绝码、permission_denials/readiness、退出码分层与脱敏事件流。
package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestStreamJsonResultLineReportsDenialsAndReadiness(t *testing.T) {
	usage := core.SessionUsage{Usage: core.Usage{PromptTokens: 10, CompletionTokens: 5}}
	meta := ResultMeta{
		DurationMS:     1234,
		NumTurns:       2,
		SessionID:      "session-1",
		PermissionMode: "default",
		PermissionDenials: []PermissionDenial{{
			ToolName:  "Write",
			ToolUseID: "call_1",
			Code:      permissions.RefusalUnattended,
		}},
		Readiness:    &loop.FinalReadiness{Attempts: 2, Missing: []string{"npm:test"}},
		UnverifiedBy: permissions.RefusalUnattended,
	}
	line := StreamJsonResultLine("the answer", usage, meta)
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed["is_error"] != false || parsed["duration_ms"] != float64(1234) || parsed["num_turns"] != float64(2) {
		t.Fatalf("result meta = %v", parsed)
	}
	if parsed["session_id"] != "session-1" || parsed["permission_mode"] != "default" {
		t.Fatalf("result identity = %v", parsed)
	}
	if parsed["unverified_by"] != permissions.RefusalUnattended {
		t.Fatalf("unverified_by = %v", parsed["unverified_by"])
	}
	denials, _ := parsed["permission_denials"].([]any)
	if len(denials) != 1 {
		t.Fatalf("permission_denials = %v", parsed["permission_denials"])
	}
	denial := denials[0].(map[string]any)
	if denial["tool_name"] != "Write" || denial["tool_use_id"] != "call_1" || denial["code"] != permissions.RefusalUnattended {
		t.Fatalf("denial = %v", denial)
	}
	readiness, _ := parsed["readiness"].(map[string]any)
	if readiness["attempts"] != float64(2) {
		t.Fatalf("readiness = %v", parsed["readiness"])
	}
	missing, _ := readiness["missing"].([]any)
	if len(missing) != 1 || missing[0] != "npm:test" {
		t.Fatalf("readiness.missing = %v", missing)
	}
}

func TestStreamJsonCallbacksCarryRefusalCodeOnDeniedToolResult(t *testing.T) {
	lines, write := collectStreamLines()
	callbacks := CreateStreamJsonCallbacks(write)
	callbacks.OnToolPermissionDenied("Write", "call_1", permissions.RefusalUnattended)
	callbacks.OnToolResult("Permission denied", "Write", "canceled", "call_1", nil)
	event := parseStreamLine(t, (*lines)[0])
	if event["refusal_code"] != permissions.RefusalUnattended {
		t.Fatalf("refusal_code = %v, want %s", event["refusal_code"], permissions.RefusalUnattended)
	}
}

func TestHeadlessExitCodeLayers(t *testing.T) {
	verificationFailed := loop.TerminationVerificationFailed
	normal := loop.TerminationNoToolCalls
	unattended := []PermissionDenial{{ToolName: "Write", ToolUseID: "call_1", Code: permissions.RefusalUnattended}}
	cases := []struct {
		name       string
		term       *loop.TerminationReason
		saveFailed bool
		readiness  *loop.FinalReadiness
		denials    []PermissionDenial
		failFlag   bool
		want       int
	}{
		{"clean run", &normal, false, nil, nil, false, 0},
		{"clean run with flag", &normal, false, nil, nil, true, 0},
		{"truncated run keeps 1", &verificationFailed, false, nil, nil, true, 1},
		{"save failure keeps 1", &normal, true, nil, nil, true, 1},
		{"readiness unmet without flag", &normal, false, &loop.FinalReadiness{Attempts: 2}, nil, false, 0},
		{"readiness unmet with flag", &normal, false, &loop.FinalReadiness{Attempts: 2}, nil, true, 3},
		{"unattended denial without flag", &normal, false, nil, unattended, false, 0},
		{"unattended denial with flag", &normal, false, nil, unattended, true, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HeadlessExitCode(tc.term, tc.saveFailed, tc.readiness, tc.denials, tc.failFlag); got != tc.want {
				t.Fatalf("exit = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestEnrichJSONOutputKeepsCleanAnswerUntouched(t *testing.T) {
	state := NewHeadlessRunState("default")
	const clean = `{"response":"hello","status":"success"}`
	if got := state.EnrichJSONOutput(clean); got != clean {
		t.Fatalf("clean payload changed: %s", got)
	}

	state.NoteDenial("Write", "call_1", permissions.RefusalUnattended)
	var parsed map[string]any
	if err := json.Unmarshal([]byte(state.EnrichJSONOutput(clean)), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed["response"] != "hello" || parsed["status"] != "success" {
		t.Fatalf("answer fields lost: %v", parsed)
	}
	denials, _ := parsed["permission_denials"].([]any)
	if len(denials) != 1 {
		t.Fatalf("permission_denials = %v", parsed["permission_denials"])
	}
	if _, ok := parsed["readiness"]; ok {
		t.Fatalf("readiness must be omitted when met: %v", parsed)
	}
}

func TestEventsJSONLIsContentFreeAndEndsWithRunDone(t *testing.T) {
	lines, write := collectStreamLines()
	sink := NewEventsJSONLSink(write)
	callbacks := sink.Callbacks()
	callbacks.OnContentComplete("secret-answer-text")
	callbacks.OnToolStart("Bash", map[string]any{"command": "echo secret-argument"}, "call_1")
	callbacks.OnToolPermissionDenied("Bash", "call_1", permissions.RefusalUnattended)
	callbacks.OnToolResult("secret-tool-output", "Bash", "canceled", "call_1", nil)
	callbacks.OnToolError("secret-error-text", "Bash")
	callbacks.OnTurnTerminated(loop.TerminationNoToolCalls, nil)
	sink.RunDone(true, 42, 1, core.SessionUsage{Usage: core.Usage{PromptTokens: 3}}, 1, nil)

	joined := strings.Join(*lines, "")
	for _, secret := range []string{"secret-answer-text", "secret-argument", "secret-tool-output", "secret-error-text"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("redacted stream leaked %q:\n%s", secret, joined)
		}
	}
	if len(*lines) < 4 {
		t.Fatalf("events = %d, want at least 4", len(*lines))
	}
	var lastSequence float64
	for index, line := range *lines {
		event := parseStreamLine(t, line)
		if event["schema_version"] != float64(machineSchemaVersion) {
			t.Fatalf("line %d schema_version = %v", index, event["schema_version"])
		}
		sequence, _ := event["sequence"].(float64)
		if sequence <= lastSequence {
			t.Fatalf("line %d sequence = %v after %v", index, sequence, lastSequence)
		}
		lastSequence = sequence
	}
	done := parseStreamLine(t, (*lines)[len(*lines)-1])
	if done["kind"] != "run_done" || done["ok"] != true || done["permission_denials"] != float64(1) {
		t.Fatalf("run_done = %v", done)
	}
	if done["duration_ms"] != float64(42) {
		t.Fatalf("run_done duration_ms = %v", done["duration_ms"])
	}
	denied := parseStreamLine(t, (*lines)[2])
	if denied["refusal_code"] != permissions.RefusalUnattended || denied["tool_name"] != "Bash" {
		t.Fatalf("permission-denied event = %v", denied)
	}
}
