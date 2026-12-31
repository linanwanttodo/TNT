// flagValidator 的等价测试：headless 专属 flag、模式冲突、权限 flag、serve 数值与已移除的 hub flag。
//
// 来源：extensions/cli/src/config/flagValidator.test.ts
package config

import (
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func hasErrorCode(result ValidationResult, code string) bool {
	for _, item := range result.Errors {
		if item.Code == code {
			return true
		}
	}
	return false
}

func TestValidateFlags(t *testing.T) {
	t.Run("format flag validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{Format: "json", Print: true}); !got.IsValid || len(got.Errors) != 0 {
			t.Fatalf("expected valid, got %+v", got)
		}
		got := ValidateFlags(ValidationOptions{Format: "json", Print: false})
		wantFormatMessage := i18n.T("cli.formatRequiresPrint", nil)
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "FORMAT_REQUIRES_PRINT" ||
			got.Errors[0].Message != wantFormatMessage {
			t.Fatalf("want %q, got %+v", wantFormatMessage, got)
		}
		if got := ValidateFlags(ValidationOptions{Format: "stream-json", Print: true}); !got.IsValid || len(got.Errors) != 0 {
			t.Fatalf("expected stream-json valid, got %+v", got)
		}

		got = ValidateFlags(ValidationOptions{Format: "xml", Print: true})
		wantMessage := i18n.T("cli.invalidFormat", map[string]any{"value": "xml", "expected": "json, stream-json, agent"})
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "INVALID_FORMAT_VALUE" ||
			got.Errors[0].Message != wantMessage {
			t.Fatalf("want %q, got %+v", wantMessage, got)
		}
	})

	t.Run("silent flag validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{Silent: true, Print: true}); !got.IsValid || len(got.Errors) != 0 {
			t.Fatalf("expected valid, got %+v", got)
		}
		got := ValidateFlags(ValidationOptions{Silent: true, Print: false})
		wantSilentMessage := i18n.T("cli.silentRequiresPrint", nil)
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "SILENT_REQUIRES_PRINT" ||
			got.Errors[0].Message != wantSilentMessage {
			t.Fatalf("want %q, got %+v", wantSilentMessage, got)
		}
	})

	t.Run("output-schema flag validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{OutputSchema: "/tmp/schema.json", Print: true}); !got.IsValid {
			t.Fatalf("expected valid, got %+v", got)
		}
		got := ValidateFlags(ValidationOptions{OutputSchema: "/tmp/schema.json", Print: false})
		want := i18n.T("cli.outputSchemaRequiresPrint", nil)
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "OUTPUT_SCHEMA_REQUIRES_PRINT" ||
			got.Errors[0].Message != want {
			t.Fatalf("want %q, got %+v", want, got)
		}
	})

	t.Run("mode flags validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{Readonly: true}); !got.IsValid {
			t.Fatalf("readonly should pass: %+v", got)
		}
		if got := ValidateFlags(ValidationOptions{Auto: true}); !got.IsValid {
			t.Fatalf("auto should pass: %+v", got)
		}
		got := ValidateFlags(ValidationOptions{Readonly: true, Auto: true})
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "CONFLICTING_MODE_FLAGS" ||
			!strings.Contains(got.Errors[0].Message, "--readonly") || !strings.Contains(got.Errors[0].Message, "--auto") {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("permission flags validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{
			Allow:   []string{"readFile", "searchCode"},
			Ask:     []string{"writeFile"},
			Exclude: []string{"Write", "Bash"},
		}); !got.IsValid {
			t.Fatalf("expected valid: %+v", got)
		}
		got := ValidateFlags(ValidationOptions{Allow: []string{"readFile", "", "searchCode"}})
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "EMPTY_ALLOW_TOOL" ||
			!strings.Contains(got.Errors[0].Message, i18n.T("cli.allowRequiresTool", nil)) {
			t.Fatalf("unexpected result: %+v", got)
		}
		got = ValidateFlags(ValidationOptions{Ask: []string{"writeFile", "   ", "editFile"}})
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "EMPTY_ASK_TOOL" {
			t.Fatalf("unexpected result: %+v", got)
		}
		got = ValidateFlags(ValidationOptions{Exclude: []string{"Write", "", "Bash"}})
		if got.IsValid || len(got.Errors) != 1 || got.Errors[0].Code != "EMPTY_EXCLUDE_TOOL" {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("multiple errors", func(t *testing.T) {
		got := ValidateFlags(ValidationOptions{
			Format:   "xml",
			Silent:   true,
			Readonly: true,
			Auto:     true,
			Allow:    []string{"readFile", ""},
		})
		if got.IsValid || len(got.Errors) <= 1 {
			t.Fatalf("expected multiple errors: %+v", got)
		}
		for _, code := range []string{
			"FORMAT_REQUIRES_PRINT", "INVALID_FORMAT_VALUE", "SILENT_REQUIRES_PRINT",
			"CONFLICTING_MODE_FLAGS", "EMPTY_ALLOW_TOOL",
		} {
			if !hasErrorCode(got, code) {
				t.Fatalf("missing code %s in %+v", code, got.Errors)
			}
		}
	})

	t.Run("config path validation", func(t *testing.T) {
		if got := ValidateFlags(ValidationOptions{Config: "./my-config.yaml"}); !got.IsValid || len(got.Errors) != 0 {
			t.Fatalf("unexpected result: %+v", got)
		}
		if got := ValidateFlags(ValidationOptions{}); !got.IsValid || len(got.Errors) != 0 {
			t.Fatalf("unexpected result: %+v", got)
		}
	})
}

func TestValidateServeFlags(t *testing.T) {
	if got := ValidateServeFlags(ServeOptions{Port: strPtr("8000"), Timeout: strPtr("300")}); !got.IsValid || len(got.Errors) != 0 {
		t.Fatalf("expected valid, got %+v", got)
	}
	if got := ValidateServeFlags(ServeOptions{}); !got.IsValid {
		t.Fatalf("expected empty options valid, got %+v", got)
	}

	got := ValidateServeFlags(ServeOptions{Port: strPtr("abc")})
	wantPortMessage := i18n.T("cli.invalidNumericFlag", map[string]any{"name": "port", "max": 65535, "value": "abc"})
	if got.IsValid || len(got.Errors) == 0 || got.Errors[0].Message != wantPortMessage {
		t.Fatalf("want %q, got %+v", wantPortMessage, got)
	}
	for _, port := range []string{"65536", "0", "80.5"} {
		if got := ValidateServeFlags(ServeOptions{Port: strPtr(port)}); got.IsValid {
			t.Fatalf("port %q should be refused", port)
		}
	}
	for _, timeout := range []string{"-1", "5m"} {
		if got := ValidateServeFlags(ServeOptions{Timeout: strPtr(timeout)}); got.IsValid {
			t.Fatalf("timeout %q should be refused", timeout)
		}
	}
	if got := ValidateServeFlags(ServeOptions{Timeout: strPtr("0")}); !got.IsValid {
		t.Fatalf("timeout 0 should be accepted: %+v", got)
	}
}

func TestValidateFlagsMaxStepsAndTimeout(t *testing.T) {
	got := ValidateFlags(ValidationOptions{Print: true, MaxSteps: floatPtr(math.NaN())})
	wantMaxStepsMessage := i18n.T("cli.invalidMaxSteps", map[string]any{"value": "NaN"})
	if got.IsValid || len(got.Errors) == 0 || got.Errors[0].Message != wantMaxStepsMessage {
		t.Fatalf("want %q, got %+v", wantMaxStepsMessage, got)
	}
	if got := ValidateFlags(ValidationOptions{Print: true, MaxSteps: floatPtr(12)}); !got.IsValid {
		t.Fatalf("valid max steps refused: %+v", got)
	}
	if got := ValidateFlags(ValidationOptions{Print: true}); !got.IsValid {
		t.Fatalf("absent max steps refused: %+v", got)
	}

	got = ValidateFlags(ValidationOptions{Print: true, TimeoutSeconds: floatPtr(math.NaN())})
	wantTimeoutMessage := i18n.T("cli.invalidRequestTimeout", map[string]any{"value": "NaN"})
	if got.IsValid || len(got.Errors) == 0 || got.Errors[0].Message != wantTimeoutMessage {
		t.Fatalf("want %q, got %+v", wantTimeoutMessage, got)
	}
	for _, timeout := range []float64{45, 0} {
		if got := ValidateFlags(ValidationOptions{Print: true, TimeoutSeconds: floatPtr(timeout)}); !got.IsValid {
			t.Fatalf("timeout %v refused: %+v", timeout, got)
		}
	}
}

func TestPermissionFlagsBesideMode(t *testing.T) {
	got := ValidateFlags(ValidationOptions{Auto: true, Allow: []string{"Bash"}})
	if got.IsValid || !hasErrorCode(got, "PERMISSION_FLAGS_IGNORED_BY_MODE") {
		t.Fatalf("expected refusal, got %+v", got)
	}
	for _, options := range []ValidationOptions{
		{Readonly: true, Exclude: []string{"Bash"}},
		{Mode: "plan", Exclude: []string{"Bash"}},
	} {
		got := ValidateFlags(options)
		if got.IsValid || !hasErrorCode(got, "PERMISSION_FLAGS_IGNORED_BY_MODE") {
			t.Fatalf("expected refusal for %+v, got %+v", options, got)
		}
	}
	got = ValidateFlags(ValidationOptions{Allow: []string{"Bash"}, Exclude: []string{"Write"}, Mode: "default"})
	if hasErrorCode(got, "PERMISSION_FLAGS_IGNORED_BY_MODE") {
		t.Fatalf("agent mode should allow overrides: %+v", got)
	}
}

func TestRequestTimeoutRequiresPrint(t *testing.T) {
	got := ValidateFlags(ValidationOptions{TimeoutSeconds: floatPtr(5)})
	if !hasErrorCode(got, "REQUEST_TIMEOUT_REQUIRES_PRINT") {
		t.Fatalf("expected refusal without print, got %+v", got)
	}
	for _, value := range []float64{5, 0} {
		got := ValidateFlags(ValidationOptions{Print: true, TimeoutSeconds: floatPtr(value)})
		if hasErrorCode(got, "REQUEST_TIMEOUT_REQUIRES_PRINT") {
			t.Fatalf("value %v should be accepted with print: %+v", value, got)
		}
	}
}

// shortcut: core/tools/builtInToolNames（batch 10）尚未落盘，测试内先内置同一份工具名清单。
var builtInToolNames = []string{
	"ApplyPatch", "Archive", "AskQuestion", "Advisor", "AstSearch", "Browser",
	"CallHierarchy", "Completion", "Computer", "Debug", "Definition", "Delete",
	"Diagnostics", "DocumentSymbol", "Edit", "Exit", "Fetch", "FindSymbol",
	"GenerateImage", "Hover", "ImportGraph", "List", "MultiEdit", "NotebookEdit",
	"Read", "References", "ReportFailure", "Bash", "Search", "CodebaseSearch",
	"Status", "Todo", "ToolSearch", "Subagent", "ListSubagents", "TaskCreate",
	"TaskGet", "TaskList", "TaskUpdate", "TaskOutput", "TaskStop", "SendMessage",
	"AssignTeamModel", "SummonTeam", "Peer", "Skills", "Sqlite", "UploadArtifact",
	"Diff", "Checklist", "Write", "WebSearch", "Workflow", "Code",
	"CheckBackgroundJob", "EnterPlanMode", "ExitPlanMode", "UpdatePlan", "Glob",
}

func TestToolNameHintsNameRealTools(t *testing.T) {
	for _, item := range []struct{ key, flag string }{
		{"cli.allowRequiresTool", "--allow"},
		{"cli.askRequiresTool", "--ask"},
		{"cli.excludeRequiresTool", "--exclude"},
	} {
		text := i18n.T(item.key, nil)
		re := regexp.MustCompile(item.flag + ` (\w+)[)）]`)
		match := re.FindStringSubmatch(text)
		if len(match) < 2 {
			t.Fatalf("%s should name a tool example: %q", item.key, text)
		}
		found := false
		for _, name := range builtInToolNames {
			if name == match[1] {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s names %q which is not a built-in tool", item.key, match[1])
		}
	}
}

func TestHubFlagsRemoved(t *testing.T) {
	got := ValidateFlags(ValidationOptions{Model: []string{"owner/pkg"}, MCP: []string{"owner/pkg"}})
	if !hasErrorCode(got, "MODEL_FLAG_REMOVED") || !hasErrorCode(got, "MCP_FLAG_REMOVED") {
		t.Fatalf("expected both removed flags refused, got %+v", got)
	}
	got = ValidateFlags(ValidationOptions{})
	if hasErrorCode(got, "MODEL_FLAG_REMOVED") || hasErrorCode(got, "MCP_FLAG_REMOVED") {
		t.Fatalf("unexpected hub flag errors: %+v", got)
	}
}

func TestHandleValidationErrorsReturnsError(t *testing.T) {
	err := HandleValidationErrors([]ValidationError{{Code: "TEST_ERROR", Message: "Test message"}})
	if err == nil || !strings.Contains(err.Error(), "validation errors") {
		t.Fatalf("unexpected error: %v", err)
	}
}
