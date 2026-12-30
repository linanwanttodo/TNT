// 文档守护：spec/modes.md 的每个模式说法都要与 Go 权限源码一致。
// 文档取自 TS 快照 extensions/cli/spec/modes.md（testdata/modes.md），源码侧改为读取 Go 实现。
// 来源：extensions/cli/src/permissions/modesDoc.test.ts
package permissions

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readSourceFile(t *testing.T, relative string) string {
	t.Helper()
	data, err := os.ReadFile(relative)
	if err != nil {
		t.Fatalf("read %s: %v", relative, err)
	}
	return string(data)
}

func readOptionalSource(t *testing.T, relative string) (string, bool) {
	t.Helper()
	data, err := os.ReadFile(relative)
	if err != nil {
		return "", false
	}
	return string(data), true
}

var (
	declaredModePattern = regexp.MustCompile(`PermissionMode\s*=\s*"(\w+)"`)
	cycleBlockPattern   = regexp.MustCompile(`var PermissionModeCycle = \[\]PermissionMode\{([^}]*)\}`)
	quotedWordPattern   = regexp.MustCompile(`"(\w+)"`)
)

func declaredModes(t *testing.T) []string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/types.go")
	matches := declaredModePattern.FindAllStringSubmatch(source, -1)
	modes := make([]string, 0, len(matches))
	seen := map[string]struct{}{}
	for _, match := range matches {
		if _, dup := seen[match[1]]; dup {
			continue
		}
		seen[match[1]] = struct{}{}
		modes = append(modes, match[1])
	}
	if len(modes) == 0 {
		t.Fatal("the mode union moved; this guard must move with it")
	}
	return modes
}

var modeConstPattern = regexp.MustCompile(`PermissionMode(\w+)`)

// modeNamesFromBlock 把 `PermissionModeDefault, PermissionModePlan, ...` 的常量写法转回模式值。
func modeNamesFromBlock(block string) []string {
	names := make([]string, 0)
	for _, match := range modeConstPattern.FindAllStringSubmatch(block, -1) {
		name := match[1]
		if name == "" {
			continue
		}
		names = append(names, strings.ToLower(name[:1])+name[1:])
	}
	return names
}

func cycleOrder(t *testing.T) []string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/types.go")
	block := cycleBlockPattern.FindStringSubmatch(source)
	if block == nil {
		t.Fatal("the cycle order moved; this guard must move with it")
	}
	return modeNamesFromBlock(block[1])
}

func hasModeSection(doc, mode string) bool {
	pattern := regexp.MustCompile("(?m)^#{2,3} `" + regexp.QuoteMeta(mode) + "`")
	return pattern.MatchString(doc)
}

func TestModesDocDeclaresModes(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	modes := declaredModes(t)
	cycle := cycleOrder(t)
	if len(doc) <= 500 {
		t.Fatalf("doc length = %d, want > 500", len(doc))
	}
	if len(modes) < 3 {
		t.Fatalf("declared modes = %v, want >= 3", modes)
	}
	if len(cycle) < 3 {
		t.Fatalf("cycle = %v, want >= 3", cycle)
	}
	for _, mode := range modes {
		if !hasModeSection(doc, mode) {
			t.Errorf("doc is missing a section for mode %q", mode)
		}
	}
}

func TestModesDocStatesCycle(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	cycle := cycleOrder(t)
	want := []string{"default", "plan", "auto", "bypassPermissions"}
	if strings.Join(cycle, ",") != strings.Join(want, ",") {
		t.Fatalf("cycle = %v, want %v", cycle, want)
	}
	labels := map[string]string{
		"default":           "Ask",
		"plan":              "Plan",
		"auto":              "Auto",
		"bypassPermissions": "YOLO",
		"dontAsk":           "Don't ask",
	}
	labelList := make([]string, 0, len(cycle)+1)
	for _, mode := range cycle {
		labelList = append(labelList, labels[mode])
	}
	labelList = append(labelList, labels[cycle[0]])
	normalized := regexp.MustCompile(`\s+`).ReplaceAllString(doc, " ")
	if !strings.Contains(normalized, strings.Join(labelList, " → ")) {
		t.Errorf("doc does not state cycle %q", strings.Join(labelList, " → "))
	}
	for _, mode := range cycle {
		if mode == "dontAsk" {
			t.Error("dontAsk must not be part of the cycle")
		}
	}
}

func TestModesDocDocumentsModeFlags(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	flags := readSourceFile(t, "../config/shared_options.go")
	flagPattern := regexp.MustCompile(`"(--(?:readonly|auto|mode))[\s<"]`)
	matches := flagPattern.FindAllStringSubmatch(flags, -1)
	seen := map[string]struct{}{}
	for _, match := range matches {
		seen[match[1]] = struct{}{}
	}
	if len(seen) < 3 {
		t.Fatalf("found only %d mode flags in shared_options.go, want >= 3", len(seen))
	}
	for flag := range seen {
		if !strings.Contains(doc, flag) {
			t.Errorf("doc does not document flag %s", flag)
		}
	}
}

func planPoliciesSource(t *testing.T) string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/default_policies.go")
	start := strings.Index(source, "PlanModePolicies")
	end := strings.Index(source, "AcceptEditsModePolicies")
	if start < 0 || end < 0 || end < start {
		t.Fatal("the plan policy list moved; this guard must move with it")
	}
	return source[start:end]
}

func TestModesDocMatchesPlanPolicies(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	plan := planPoliciesSource(t)

	docsOnly := regexp.MustCompile(`DocsOnly:\s*true`).MatchString(plan)
	docMentionsDocumentation := regexp.MustCompile(`(?i)documentation`).MatchString(doc)
	if docsOnly != docMentionsDocumentation {
		t.Errorf("plan docsOnly=%v, doc mentions documentation=%v", docsOnly, docMentionsDocumentation)
	}

	readOnly := regexp.MustCompile(`ReadOnlyOnly:\s*true`).MatchString(plan)
	docMentionsNonWriting := regexp.MustCompile(`(?i)non-writing`).MatchString(doc)
	if readOnly != docMentionsNonWriting {
		t.Errorf("plan readOnlyOnly=%v, doc mentions non-writing=%v", readOnly, docMentionsNonWriting)
	}

	wildcard := regexp.MustCompile(`\{Tool:\s*"\*",\s*Permission:\s*(?:"(\w+)"|Permission(\w+))\}`).FindStringSubmatch(plan)
	if wildcard == nil || (wildcard[1] != "ask" && wildcard[2] != "Ask") {
		t.Errorf("plan wildcard policy = %v, want ask", wildcard)
	}
	if !strings.Contains(doc, "MCP") {
		t.Error("doc should mention MCP")
	}
}

func TestModesDocMatchesWorkspaceVisibility(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	statusBar, ok := readOptionalSource(t, "../ui/components/bottom_status_bar.go")
	if !ok {
		t.Skip("TUI 状态栏（batch 18-20）尚未移植，待落盘后校验工作区名可见性")
	}
	docMentions := regexp.MustCompile(`(?i)workspace name`).MatchString(doc)
	shows := strings.Contains(statusBar, `key="workspace"`) || strings.Contains(statusBar, `"workspace"`)
	if docMentions != shows {
		t.Errorf("doc mentions workspace name=%v, status bar shows=%v", docMentions, shows)
	}
}

func TestModesDocMatchesValidatorAndResolver(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	validator := readSourceFile(t, "../config/flag_validator.go")
	if strings.Contains(doc, "PERMISSION_FLAGS_IGNORED_BY_MODE") != strings.Contains(validator, "PERMISSION_FLAGS_IGNORED_BY_MODE") {
		t.Error("doc and validator disagree on PERMISSION_FLAGS_IGNORED_BY_MODE")
	}
	resolver := readSourceFile(t, "../config/flag_processor.go")
	if regexp.MustCompile(`defaultMode`).MatchString(doc) != regexp.MustCompile(`settingsDefaultMode|SettingsDefaultMode`).MatchString(resolver) {
		t.Error("doc and resolver disagree on defaultMode")
	}
	if strings.Contains(doc, "settings.json") != strings.Contains(resolver, "requireSettingsMode") {
		t.Error("doc and resolver disagree on settings.json")
	}
}

func TestModesDocMatchesAutoClassifier(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	auto, ok := readOptionalSource(t, "../../core/permissions/auto_mode.go")
	if !ok {
		t.Skip("auto 分类器（core/permissions/autoMode，属 09.1）尚未落盘")
	}
	if !regexp.MustCompile("(?m)^## `auto`").MatchString(doc) {
		t.Error("doc should have the auto section")
	}
	if strings.Contains(doc, "AUTO_SAFE_TOOLS") != regexp.MustCompile(`AutoSafeTools`).MatchString(auto) {
		t.Error("doc and auto_mode.go disagree on AUTO_SAFE_TOOLS")
	}
	if strings.Contains(doc, "AUTO_DENIAL_LIMITS") != regexp.MustCompile(`AutoDenialLimits`).MatchString(auto) {
		t.Error("doc and auto_mode.go disagree on AUTO_DENIAL_LIMITS")
	}
	if strings.Contains(doc, "classifyAutoAction") != regexp.MustCompile(`ClassifyAutoAction`).MatchString(auto) {
		t.Error("doc and auto_mode.go disagree on classifyAutoAction")
	}
	if regexp.MustCompile(`auto[^.]{0,80}refused at startup`).MatchString(doc) ||
		regexp.MustCompile(`refused at startup[^.]{0,80}auto`).MatchString(doc) {
		t.Error("doc must not say auto is refused at startup")
	}
}

func TestModesDocDoesNotReviveUpstreamNormal(t *testing.T) {
	doc := readSourceFile(t, "testdata/modes.md")
	if strings.Contains(doc, "`normal`") {
		t.Error("doc revives the upstream normal mode")
	}
	if regexp.MustCompile(`(?i)Hidden to save space`).MatchString(doc) {
		t.Error("doc revives the hidden directory claim")
	}
}
