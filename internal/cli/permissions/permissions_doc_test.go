// 文档守护：spec/permissions.md 的每条承诺都要与 Go 权限源码一致，安全相关项双向断言。
// 文档取自 TS 快照 extensions/cli/spec/permissions.md（testdata/permissions.md），源码侧改为读取 Go 实现。
// 来源：extensions/cli/src/permissions/permissionsDoc.test.ts
package permissions

import (
	"regexp"
	"strings"
	"testing"
)

func declaredPolicyValues(t *testing.T) []string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/types.go")
	match := regexp.MustCompile(`PermissionPolicy\s*=\s*"(\w+)"`).FindAllStringSubmatch(source, -1)
	values := make([]string, 0, len(match))
	seen := map[string]struct{}{}
	for _, m := range match {
		if _, dup := seen[m[1]]; dup {
			continue
		}
		seen[m[1]] = struct{}{}
		values = append(values, m[1])
	}
	if len(values) == 0 {
		t.Fatal("the PermissionPolicy union moved; this guard must move with it")
	}
	return values
}

func declaredModeValues(t *testing.T) []string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/types.go")
	match := regexp.MustCompile(`PermissionMode\s*=\s*"(\w+)"`).FindAllStringSubmatch(source, -1)
	values := make([]string, 0, len(match))
	seen := map[string]struct{}{}
	for _, m := range match {
		if _, dup := seen[m[1]]; dup {
			continue
		}
		seen[m[1]] = struct{}{}
		values = append(values, m[1])
	}
	if len(values) == 0 {
		t.Fatal("the PermissionMode union moved; this guard must move with it")
	}
	return values
}

func absolutePolicyModeValues(t *testing.T) []string {
	t.Helper()
	source := readSourceFile(t, "../../core/permissions/types.go")
	block := regexp.MustCompile(`var AbsolutePolicyModes = \[\]PermissionMode\{([^}]*)\}`).FindStringSubmatch(source)
	if block == nil {
		t.Fatal("AbsolutePolicyModes moved; this guard must move with it")
	}
	return modeNamesFromBlock(block[1])
}

func TestPermissionsDocDeclaresPoliciesAndModes(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	if len(doc) <= 1200 {
		t.Fatalf("doc length = %d, want > 1200", len(doc))
	}
	if len(declaredPolicyValues(t)) < 3 {
		t.Fatal("PermissionPolicy union must declare at least 3 values")
	}
	if len(declaredModeValues(t)) < 3 {
		t.Fatal("PermissionMode union must declare at least 3 values")
	}
	for _, permission := range declaredPolicyValues(t) {
		if !strings.Contains(doc, "`"+permission+"`") {
			t.Errorf("doc is missing permission %q", permission)
		}
	}
	for _, mode := range declaredModeValues(t) {
		if !strings.Contains(doc, "`"+mode+"`") {
			t.Errorf("doc is missing mode %q", mode)
		}
	}
	if strings.Contains(doc, "`normal`") {
		t.Error("doc must not mention the retired normal mode")
	}
}

func TestPermissionsDocListsSourcesInResolverOrder(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	rules, ok := readOptionalSource(t, "../../core/permissions/rules.go")
	if !ok {
		t.Skip("internal/core/permissions/rules.go（属 09.1）尚未落盘")
	}
	start := strings.Index(rules, "func ResolvePermissionPrecedence")
	if start < 0 {
		start = strings.Index(rules, "func resolvePermissionPrecedence")
	}
	if start < 0 {
		t.Skip("core rules.go 的 resolvePermissionPrecedence 尚未落盘")
	}
	body := rules[start:]
	layers := []struct {
		marker string
		label  string
	}{
		{"CommandLineFlags", "Command-line flags"},
		{"SettingsPolicies", "settings.json"},
		{"GetDefaultToolPolicies", "Default policies"},
	}
	positions := make([]int, 0, len(layers))
	for _, layer := range layers {
		markerAt := strings.Index(body, layer.marker)
		labelAt := strings.Index(doc, layer.label)
		if markerAt < 0 || labelAt < 0 {
			t.Fatalf("layer %s missing (resolver=%d doc=%d)", layer.label, markerAt, labelAt)
		}
		positions = append(positions, labelAt)
	}
	// 文档中的层顺序必须与 resolver 应用顺序一致。
	order := make([]int, 0, len(layers))
	for _, layer := range layers {
		order = append(order, strings.Index(body, layer.marker))
	}
	for i := 1; i < len(order); i++ {
		if order[i] < order[i-1] {
			t.Errorf("resolver markers out of order: %v", order)
		}
	}
	for i := 1; i < len(positions); i++ {
		if positions[i] < positions[i-1] {
			t.Errorf("doc layer positions out of order: %v", positions)
		}
	}
}

func TestPermissionsDocMatchesHeadlessDefaults(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	policies := readSourceFile(t, "../../core/permissions/default_policies.go")
	defaultDenies := regexp.MustCompile(`writePermission\s*:=\s*(?:"ask"|PermissionAsk)`).MatchString(policies)
	docClaim := strings.Contains(doc, "Headless runs cannot answer an `ask`")
	if docClaim != defaultDenies {
		t.Errorf("doc headless claim=%v, defaults deny writes=%v", docClaim, defaultDenies)
	}
}

func TestPermissionsDocMatchesExcludeMapping(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	checker, ok := readOptionalSource(t, "../../core/permissions/permission_checker.go")
	if !ok {
		t.Skip("internal/core/permissions/permission_checker.go（属 09.1）尚未落盘")
	}
	disables := strings.Contains(checker, "ToolPolicyDisabled")
	if strings.Contains(doc, "disabled") != disables {
		t.Errorf("doc mentions disabled=%v, checker maps exclude to disabled=%v", strings.Contains(doc, "disabled"), disables)
	}
}

func TestPermissionsDocMatchesAbsoluteModes(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	service, ok := readOptionalSource(t, "../../core/permissions/engine.go")
	if !ok {
		t.Skip("internal/core/permissions/engine.go（属 09.1）尚未落盘")
	}
	if !regexp.MustCompile(`IsAbsolutePolicyMode\(`).MatchString(service) {
		t.Error("engine.go should consult IsAbsolutePolicyMode")
	}
	modes := absolutePolicyModeValues(t)
	if len(modes) < 2 {
		t.Fatalf("absolute modes = %v, want >= 2", modes)
	}
	allModes := declaredModeValues(t)
	sentence := regexp.MustCompile(`\s+`).ReplaceAllString(doc, " ")
	if !strings.Contains(sentence, "do not consult") {
		t.Error("doc should state which modes do not consult the layers")
	}
	for _, mode := range modes {
		if !regexp.MustCompile("`" + regexp.QuoteMeta(mode) + "`[^.]*do not consult").MatchString(sentence) {
			t.Errorf("doc should say `%s` does not consult the layers", mode)
		}
	}
	for _, mode := range allModes {
		if strings.Contains(strings.Join(modes, ","), mode) {
			continue
		}
		if regexp.MustCompile("`" + regexp.QuoteMeta(mode) + "`[^.]*do not consult").MatchString(sentence) {
			t.Errorf("doc must not say `%s` does not consult the layers", mode)
		}
	}
}

func TestPermissionsDocStatesFlagOrder(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	rules, ok := readOptionalSource(t, "../../core/permissions/rules.go")
	if !ok {
		t.Skip("internal/core/permissions/rules.go（属 09.1）尚未落盘")
	}
	start := strings.Index(rules, "func RuleListsToPolicies")
	if start < 0 {
		start = strings.Index(rules, "func ruleListsToPolicies")
	}
	if start < 0 {
		t.Skip("core rules.go 的 RuleListsToPolicies 尚未落盘")
	}
	body := rules[start:]
	exclude := strings.Index(body, "Deny")
	if exclude < 0 {
		exclude = strings.Index(body, "deny")
	}
	ask := strings.Index(body, "Ask")
	if ask < 0 {
		ask = strings.Index(body, "ask")
	}
	allow := strings.Index(body, "Allow")
	if allow < 0 {
		allow = strings.Index(body, "allow")
	}
	if exclude < 0 || ask < 0 || allow < 0 || !(exclude < ask && ask < allow) {
		t.Fatalf("rule list order exclude=%d ask=%d allow=%d, want exclude < ask < allow", exclude, ask, allow)
	}
	sentence := regexp.MustCompile(`\s+`).ReplaceAllString(doc, " ")
	if !regexp.MustCompile("`--exclude` is pushed before `--ask` before `--allow`").MatchString(sentence) {
		t.Error("doc should state --exclude before --ask before --allow")
	}
}

func TestPermissionsDocDoesNotReviveUpstreamNames(t *testing.T) {
	doc := readSourceFile(t, "testdata/permissions.md")
	for _, stale := range []string{"write_file", "run_terminal_command", "Read(*)"} {
		if strings.Contains(doc, stale) {
			t.Errorf("doc revives upstream name %q", stale)
		}
	}
	if regexp.MustCompile(`(?i)secure by default`).MatchString(doc) {
		t.Error("doc revives the secure-by-default claim")
	}
}
