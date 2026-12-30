// 权限检查器：工具/参数匹配、策略首个匹配生效、动态判定收窄、危险命令与破坏性命令升级、
// 文档限定、工作区边界、附件存储白名单。
// 来源：extensions/cli/src/permissions/permissionChecker.test.ts
package permissions

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type mockPolicyCall struct {
	basePolicy string
	args       map[string]any
}

// toolPolicyMock 模拟工具的 evaluateToolCallPolicy：可返回固定值或回显 basePolicy。
type toolPolicyMock struct {
	mu    sync.Mutex
	echo  bool
	value string
	calls []mockPolicyCall
}

func (m *toolPolicyMock) handler(basePolicy any, args map[string]any) any {
	m.mu.Lock()
	m.calls = append(m.calls, mockPolicyCall{basePolicy: fmt.Sprint(basePolicy), args: args})
	echo, value := m.echo, m.value
	m.mu.Unlock()
	if echo {
		return basePolicy
	}
	return coreperm.ToolPolicyVerdict(value)
}

func (m *toolPolicyMock) mockReturnValue(value string) {
	m.mu.Lock()
	m.echo = false
	m.value = value
	m.mu.Unlock()
}

func (m *toolPolicyMock) mockImplementationEcho() {
	m.mu.Lock()
	m.echo = true
	m.mu.Unlock()
}

func (m *toolPolicyMock) mockReset() {
	m.mu.Lock()
	m.echo = false
	m.value = ""
	m.calls = nil
	m.mu.Unlock()
}

func (m *toolPolicyMock) mockClear() {
	m.mu.Lock()
	m.calls = nil
	m.mu.Unlock()
}

func (m *toolPolicyMock) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *toolPolicyMock) lastCall() mockPolicyCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return mockPolicyCall{}
	}
	return m.calls[len(m.calls)-1]
}

var (
	bashMock   toolPolicyMock
	searchMock toolPolicyMock
)

// setupMockToolCatalog 用两个 mock 工具替换内置工具表；TS 在模块顶层清空数组，
// Go 在每个用例开始时替换并在结束时恢复。
func setupMockToolCatalog(t *testing.T) {
	t.Helper()
	wrap := func(mock *toolPolicyMock) func(coreperm.ToolPolicyVerdict, map[string]any) coreperm.ToolPolicyVerdict {
		return func(base coreperm.ToolPolicyVerdict, args map[string]any) coreperm.ToolPolicyVerdict {
			return coreperm.ToolPolicyVerdict(fmt.Sprint(mock.handler(string(base), args)))
		}
	}
	coreperm.RegisterCliToolCatalog(func(toolName string) *coreperm.PermissionToolInfo {
		switch toolName {
		case "Bash":
			return &coreperm.PermissionToolInfo{EvaluateToolCallPolicy: wrap(&bashMock)}
		case "Search":
			readonly := true
			return &coreperm.PermissionToolInfo{Readonly: &readonly, EvaluateToolCallPolicy: wrap(&searchMock)}
		}
		return nil
	}, nil)
	t.Cleanup(tools.RegisterBuiltInToolPermissionCatalog)
}

func check(t *testing.T, name string, args map[string]any, policies []coreperm.ToolPermissionPolicy) coreperm.PermissionCheckResult {
	t.Helper()
	return CheckToolPermission(
		coreperm.ToolCallRequest{Name: name, Arguments: args},
		coreperm.ToolPermissions{Policies: policies},
	)
}

func TestMatchesToolPatternExactAndWildcards(t *testing.T) {
	cases := []struct {
		tool    string
		pattern string
		want    bool
	}{
		{"readFile", "readFile", true},
		{"writeFile", "readFile", false},
		{"anyTool", "*", true},
		{"readFile", "*", true},
		{"", "*", true},
		{"external_ide_getDiagnostics", "external_*", true},
		{"external_filesystem_read", "external_*", true},
		{"builtin_readFile", "external_*", false},
		{"readFile", "*File", true},
		{"writeFile", "*File", true},
		{"readData", "*File", false},
		{"test_function_123", "test_*_123", true},
		{"test_abc_123", "test_*_123", true},
		{"test_function_456", "test_*_123", false},
		{"", "", true},
		{"tool", "", false},
		{"", "tool", false},
		{"test.file", "test.file", true},
		{"test_file", "test.file", false},
		{"test[file]", "test[file]", true},
		{"testa", "test[abc]", false},
		{"test[abc]", "test[abc]", true},
		{"test(abc)", "test(abc)", true},
		{"test+plus", "test+plus", true},
		{"test^caret", "test^caret", true},
		{"test$dollar", "test$dollar", true},
		{"test{brace}", "test{brace}", true},
		{"test|pipe", "test|pipe", true},
		{`test\backslash`, `test\backslash`, true},
		{"test[abc].txt", "test[abc].*", true},
		{"test[abc]_file", "test[abc].*", false},
		{"external_tool[1]", "external_*", true},
		{"file.test.txt", "*.test.*", true},
		{"(tool)_name", "(tool)*", true},
		{"tool+plus_extra", "tool+plus*", true},
	}
	for _, tc := range cases {
		if got := MatchesToolPattern(tc.tool, tc.pattern, nil); got != tc.want {
			t.Errorf("MatchesToolPattern(%q, %q) = %v, want %v", tc.tool, tc.pattern, got, tc.want)
		}
	}
}

func TestMatchesToolPatternBashCommands(t *testing.T) {
	cases := []struct {
		tool    string
		pattern string
		args    map[string]any
		want    bool
	}{
		{"Bash", "Bash(ls*)", map[string]any{"command": "ls"}, true},
		{"Bash", "Bash(ls*)", map[string]any{"command": "ls -la"}, true},
		{"Bash", "Bash(ls*)", map[string]any{"command": "pwd"}, false},
		{"Bash", "Bash(git*)", map[string]any{"command": "git status"}, true},
		{"Bash", "Bash(git*)", map[string]any{"command": "git commit"}, true},
		{"Bash", "Bash(git*)", map[string]any{"command": "npm install"}, false},
		{"Bash", "Bash(ls)", map[string]any{"command": "ls"}, true},
		{"Bash", "Bash(ls)", map[string]any{"command": "ls -la"}, false},
		{"Read", "Bash(ls*)", map[string]any{"command": "ls"}, false},
		{"Write", "Bash(git*)", map[string]any{"command": "git status"}, false},
		{"Bash", "Bash(ls*)", map[string]any{}, false},
		{"Bash", "Bash(ls*)", map[string]any{"other": "value"}, false},
		{"Bash", "Bash(npm*)", map[string]any{"command": "npm install"}, true},
		{"Bash", "Bash(npm*)", map[string]any{"command": "npm run build"}, true},
		{"Bash", "Bash(git*commit*)", map[string]any{"command": "git commit -m 'test'"}, true},
	}
	for _, tc := range cases {
		if got := MatchesToolPattern(tc.tool, tc.pattern, tc.args); got != tc.want {
			t.Errorf("MatchesToolPattern(%q, %q, %v) = %v, want %v", tc.tool, tc.pattern, tc.args, got, tc.want)
		}
	}
}

func TestMatchesArgumentsBasics(t *testing.T) {
	if !MatchesArguments(map[string]any{"path": "/test.txt"}, nil) {
		t.Error("no patterns should match")
	}
	if !MatchesArguments(map[string]any{}, nil) || !MatchesArguments(map[string]any{"any": "value"}, nil) {
		t.Error("no patterns should match")
	}
	if !MatchesArguments(map[string]any{"path": "/test.txt", "mode": "read"}, map[string]any{"path": "/test.txt"}) {
		t.Error("exact argument should match")
	}
	if MatchesArguments(map[string]any{"path": "/test.txt", "mode": "read"}, map[string]any{"path": "/other.txt"}) {
		t.Error("different argument should not match")
	}
	if !MatchesArguments(map[string]any{"path": "/any/file.txt", "mode": "write"}, map[string]any{"path": "*", "mode": "write"}) {
		t.Error("wildcard should match")
	}
	if MatchesArguments(map[string]any{"path": "/test.txt", "mode": "read", "format": "json"}, map[string]any{"path": "/test.txt", "mode": "write"}) {
		t.Error("all patterns must match")
	}
	if MatchesArguments(map[string]any{"path": "/test.txt"}, map[string]any{"path": "/test.txt", "mode": "read"}) {
		t.Error("missing argument must not match")
	}
	if !MatchesArguments(map[string]any{"count": 42, "enabled": true}, map[string]any{"count": 42, "enabled": true}) {
		t.Error("typed values should match")
	}
	if MatchesArguments(map[string]any{"count": 42}, map[string]any{"count": "42"}) {
		t.Error("string vs number must not match")
	}
}

func TestMatchesArgumentsGlobPatterns(t *testing.T) {
	args := map[string]any{
		"command":   "cd ../projects && ls",
		"file_path": "/src/file.ts",
	}
	checks := []struct {
		patterns map[string]any
		want     bool
	}{
		{map[string]any{"command": "cd*"}, true},
		{map[string]any{"command": "*ls"}, true},
		{map[string]any{"command": "*&&*"}, true},
		{map[string]any{"command": "pwd*"}, false},
		{map[string]any{"file_path": "*.ts"}, true},
		{map[string]any{"file_path": "/src/*"}, true},
		{map[string]any{"file_path": "**/file.ts"}, true},
		{map[string]any{"file_path": "*.js"}, false},
	}
	for _, tc := range checks {
		if got := MatchesArguments(args, tc.patterns); got != tc.want {
			t.Errorf("MatchesArguments(%v) = %v, want %v", tc.patterns, got, tc.want)
		}
	}
}

func TestMatchesArgumentsQuestionMarkAndComplexGlobs(t *testing.T) {
	args := map[string]any{"command": "git add", "file": "test1.js"}
	for _, tc := range []struct {
		patterns map[string]any
		want     bool
	}{
		{map[string]any{"command": "git a?d"}, true},
		{map[string]any{"command": "git a??d"}, false},
		{map[string]any{"file": "test?.js"}, true},
		{map[string]any{"file": "test??.js"}, false},
	} {
		if got := MatchesArguments(args, tc.patterns); got != tc.want {
			t.Errorf("%v = %v, want %v", tc.patterns, got, tc.want)
		}
	}

	complexArgs := map[string]any{
		"command": "npm run test:unit",
		"path":    "/home/user/projects/myapp/src/utils/helper.ts",
	}
	for _, tc := range []struct {
		patterns map[string]any
		want     bool
	}{
		{map[string]any{"command": "npm * test:*"}, true},
		{map[string]any{"command": "npm run *:unit"}, true},
		{map[string]any{"path": "**/src/**/*.ts"}, true},
		{map[string]any{"path": "/home/*/projects/*/src/**"}, true},
		{map[string]any{"command": "yarn *"}, false},
	} {
		if got := MatchesArguments(complexArgs, tc.patterns); got != tc.want {
			t.Errorf("%v = %v, want %v", tc.patterns, got, tc.want)
		}
	}
}

func TestMatchesArgumentsEscapesRegexAndCoercesValues(t *testing.T) {
	args := map[string]any{
		"command": "echo 'test.pattern'",
		"regex":   "test[0-9]+",
		"special": "file(1).txt",
	}
	for _, tc := range []struct {
		patterns map[string]any
		want     bool
	}{
		{map[string]any{"command": "*'test.pattern'*"}, true},
		{map[string]any{"regex": "test[0-9]+"}, true},
		{map[string]any{"special": "file(1).txt"}, true},
		{map[string]any{"special": "file(*).txt"}, true},
		{map[string]any{"command": "*test_pattern*"}, false},
		{map[string]any{"regex": "test*"}, true},
	} {
		if got := MatchesArguments(args, tc.patterns); got != tc.want {
			t.Errorf("%v = %v, want %v", tc.patterns, got, tc.want)
		}
	}

	coerced := map[string]any{
		"port":     3000,
		"enabled":  true,
		"count":    nil,
		"items":    []any{1, 2, 3},
		"empty":    "",
		"zero":     0,
		"falseVal": false,
	}
	for _, tc := range []struct {
		patterns map[string]any
		want     bool
	}{
		{map[string]any{"port": "30*"}, true},
		{map[string]any{"enabled": "tr*"}, true},
		{map[string]any{"count": "*"}, true},
		{map[string]any{"items": "*,*,*"}, true},
		{map[string]any{"port": "40*"}, false},
		{map[string]any{"enabled": "fa*"}, false},
		{map[string]any{"empty": "*"}, true},
		{map[string]any{"zero": "*"}, true},
		{map[string]any{"falseVal": "*"}, true},
		{map[string]any{"empty": "nonempty*"}, false},
		{map[string]any{"zero": "1*"}, false},
	} {
		if got := MatchesArguments(coerced, tc.patterns); got != tc.want {
			t.Errorf("coerced %v = %v, want %v", tc.patterns, got, tc.want)
		}
	}
}

func TestMatchesArgumentsObjectEquality(t *testing.T) {
	// TS 用引用相等；Go 的 map 不可比较，core 用 reflect.DeepEqual（结构相等）。
	configObj := map[string]any{"host": "localhost", "port": 3000}
	optionsArray := []any{"verbose", "debug"}
	args := map[string]any{"config": configObj, "options": optionsArray}
	if !MatchesArguments(args, map[string]any{"config": configObj, "options": optionsArray}) {
		t.Error("same object should match")
	}
	if MatchesArguments(args, map[string]any{"config": map[string]any{"host": "localhost", "port": 8080}}) {
		t.Error("different object should not match")
	}
}

func TestCheckToolPermissionBasicOutcomes(t *testing.T) {
	result := check(t, "readFile", map[string]any{"path": "/test.txt"}, []coreperm.ToolPermissionPolicy{{Tool: "readFile", Permission: "allow"}})
	if result.Permission != "allow" || result.MatchedPolicy == nil || result.MatchedPolicy.Tool != "readFile" {
		t.Errorf("allow result = %#v", result)
	}

	result = check(t, "writeFile", map[string]any{"path": "/test.txt", "content": "hello"}, []coreperm.ToolPermissionPolicy{{Tool: "writeFile", Permission: "ask"}})
	if result.Permission != "ask" || result.MatchedPolicy == nil || result.MatchedPolicy.Tool != "writeFile" {
		t.Errorf("ask result = %#v", result)
	}

	result = check(t, "runTerminalCommand", map[string]any{"command": "rm -rf /"}, []coreperm.ToolPermissionPolicy{{Tool: "runTerminalCommand", Permission: "exclude"}})
	if result.Permission != "exclude" || result.MatchedPolicy == nil || result.MatchedPolicy.Tool != "runTerminalCommand" {
		t.Errorf("exclude result = %#v", result)
	}
}

func TestCheckToolPermissionWildcardsAndArgumentMatching(t *testing.T) {
	policies := []coreperm.ToolPermissionPolicy{
		{Tool: "external_*", Permission: "ask"},
		{Tool: "*", Permission: "allow"},
	}
	external := check(t, "external_ide_getDiagnostics", map[string]any{}, policies)
	if external.Permission != "ask" || external.MatchedPolicy == nil || external.MatchedPolicy.Tool != "external_*" {
		t.Errorf("external result = %#v", external)
	}
	builtin := check(t, "readFile", map[string]any{"path": "/test.txt"}, policies)
	if builtin.Permission != "allow" || builtin.MatchedPolicy == nil || builtin.MatchedPolicy.Tool != "*" {
		t.Errorf("builtin result = %#v", builtin)
	}

	argPolicies := []coreperm.ToolPermissionPolicy{
		{Tool: "writeFile", Permission: "exclude", ArgumentMatches: map[string]any{"path": "/sensitive.txt"}},
		{Tool: "writeFile", Permission: "allow"},
	}
	if got := check(t, "writeFile", map[string]any{"path": "/sensitive.txt", "content": "data"}, argPolicies).Permission; got != "exclude" {
		t.Errorf("sensitive = %q, want exclude", got)
	}
	if got := check(t, "writeFile", map[string]any{"path": "/normal.txt", "content": "data"}, argPolicies).Permission; got != "allow" {
		t.Errorf("normal = %q, want allow", got)
	}
}

func TestCheckToolPermissionFallbackAndStarOrder(t *testing.T) {
	if got := check(t, "unknownTool", map[string]any{}, []coreperm.ToolPermissionPolicy{{Tool: "specificTool", Permission: "allow"}}).Permission; got != "ask" {
		t.Errorf("unknown tool = %q, want ask", got)
	}

	starFirst := check(t, "Write", map[string]any{}, []coreperm.ToolPermissionPolicy{
		{Tool: "*", Permission: "allow"},
		{Tool: "Write", Permission: "exclude"},
	})
	if starFirst.Permission != "allow" {
		t.Errorf("star first = %q, want allow", starFirst.Permission)
	}

	starLast := []coreperm.ToolPermissionPolicy{
		{Tool: "Write", Permission: "exclude"},
		{Tool: "*", Permission: "allow"},
	}
	if got := check(t, "Write", map[string]any{}, starLast).Permission; got != "exclude" {
		t.Errorf("star last Write = %q, want exclude", got)
	}
	if got := check(t, "Read", map[string]any{}, starLast).Permission; got != "allow" {
		t.Errorf("star last Read = %q, want allow", got)
	}
}

func TestCheckToolPermissionBashCommandPatterns(t *testing.T) {
	policies := []coreperm.ToolPermissionPolicy{
		{Tool: "Bash(ls*)", Permission: "allow"},
		{Tool: "Bash(git*)", Permission: "ask"},
		{Tool: "Bash", Permission: "ask"},
	}
	ls := check(t, "Bash", map[string]any{"command": "ls -la"}, policies)
	if ls.Permission != "allow" || ls.MatchedPolicy == nil || ls.MatchedPolicy.Tool != "Bash(ls*)" {
		t.Errorf("ls result = %#v", ls)
	}
	git := check(t, "Bash", map[string]any{"command": "git status"}, policies)
	if git.Permission != "ask" || git.MatchedPolicy == nil || git.MatchedPolicy.Tool != "Bash(git*)" {
		t.Errorf("git result = %#v", git)
	}
	npm := check(t, "Bash", map[string]any{"command": "npm install"}, policies)
	if npm.Permission != "ask" || npm.MatchedPolicy == nil || npm.MatchedPolicy.Tool != "Bash" {
		t.Errorf("npm result = %#v", npm)
	}
}

func TestCheckToolPermissionArgumentGlobPatterns(t *testing.T) {
	policies := []coreperm.ToolPermissionPolicy{
		{Tool: "Bash", Permission: "exclude", ArgumentMatches: map[string]any{"command": "rm*"}},
		{Tool: "Write", Permission: "ask", ArgumentMatches: map[string]any{"file_path": "**/*.ts"}},
		{Tool: "Write", Permission: "allow"},
	}
	rm := check(t, "Bash", map[string]any{"command": "rm -rf /"}, policies)
	if rm.Permission != "exclude" || rm.MatchedPolicy == nil || rm.MatchedPolicy.ArgumentMatches["command"] != "rm*" {
		t.Errorf("rm result = %#v", rm)
	}
	ts := check(t, "Write", map[string]any{"file_path": "/src/components/Button.ts"}, policies)
	if ts.Permission != "ask" || ts.MatchedPolicy == nil || ts.MatchedPolicy.ArgumentMatches["file_path"] != "**/*.ts" {
		t.Errorf("ts result = %#v", ts)
	}
	js := check(t, "Write", map[string]any{"file_path": "/src/utils/helper.js"}, policies)
	if js.Permission != "allow" || js.MatchedPolicy == nil || js.MatchedPolicy.ArgumentMatches != nil {
		t.Errorf("js result = %#v", js)
	}
}

// --- 动态判定 ---

var bashAllowAll = []coreperm.ToolPermissionPolicy{
	{Tool: "Bash", Permission: "allow"},
	{Tool: "*", Permission: "ask"},
}

var bashAskAll = []coreperm.ToolPermissionPolicy{
	{Tool: "Bash", Permission: "ask"},
	{Tool: "*", Permission: "ask"},
}

func TestDynamicEvaluationBashAllow(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()

	bashMock.mockReturnValue("allowedWithoutPermission")
	result := check(t, "Bash", map[string]any{"command": "echo hello"}, bashAllowAll)
	if result.Permission != "allow" {
		t.Errorf("permission = %q, want allow", result.Permission)
	}
	if call := bashMock.lastCall(); call.basePolicy != "allowedWithoutPermission" {
		t.Errorf("base policy = %q, want allowedWithoutPermission", call.basePolicy)
	}

	bashMock.mockReturnValue("allowedWithPermission")
	result = check(t, "Bash", map[string]any{"command": "curl https://example.com"}, bashAllowAll)
	if result.Permission != "ask" || result.Reason != coreperm.DangerousAllowNotice {
		t.Errorf("curl result = %#v, want ask + DangerousAllowNotice", result)
	}

	bashMock.mockReturnValue("disabled")
	result = check(t, "Bash", map[string]any{"command": "eval 'echo safe'"}, bashAllowAll)
	if result.Permission != "exclude" {
		t.Errorf("eval result = %q, want exclude", result.Permission)
	}

	bashMock.mockReset()
	bashMock.mockReturnValue("disabled")
	result = check(t, "Bash", map[string]any{"command": "sudo rm -rf /"}, bashAllowAll)
	if result.Permission != "exclude" {
		t.Errorf("sudo result = %q, want exclude", result.Permission)
	}
}

func TestDynamicEvaluationBashAsk(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()

	bashMock.mockReturnValue("allowedWithoutPermission")
	result := check(t, "Bash", map[string]any{"command": "echo hello"}, bashAskAll)
	if result.Permission != "ask" {
		t.Errorf("echo result = %q, want ask", result.Permission)
	}
	if call := bashMock.lastCall(); call.basePolicy != "allowedWithPermission" {
		t.Errorf("base policy = %q, want allowedWithPermission", call.basePolicy)
	}

	result = check(t, "Bash", map[string]any{"command": "curl https://example.com"}, bashAskAll)
	if result.Permission != "ask" {
		t.Errorf("curl result = %q, want ask", result.Permission)
	}

	bashMock.mockReturnValue("disabled")
	result = check(t, "Bash", map[string]any{"command": "eval 'echo safe'"}, bashAskAll)
	if result.Permission != "exclude" {
		t.Errorf("eval result = %q, want exclude", result.Permission)
	}

	result = check(t, "Bash", map[string]any{"command": "rm -rf /tmp/important"}, bashAskAll)
	if result.Permission != "exclude" {
		t.Errorf("rm -rf result = %q, want exclude", result.Permission)
	}
}

func TestDynamicEvaluationBashExclude(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()
	bashMock.mockReturnValue("allowedWithoutPermission")

	result := check(t, "Bash", map[string]any{"command": "echo hello"}, []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "exclude"}})
	if result.Permission != "exclude" {
		t.Errorf("exclude result = %q, want exclude", result.Permission)
	}
	if bashMock.callCount() != 0 {
		t.Error("exclude is final: dynamic evaluation must not be consulted")
	}
}

func TestDynamicEvaluationComprehensiveCommands(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()
	policies := []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}}

	cases := []struct {
		command       string
		dynamicResult string
		expected      string
	}{
		{"ls", "allowedWithoutPermission", "allow"},
		{"pwd", "allowedWithoutPermission", "allow"},
		{"date", "allowedWithoutPermission", "allow"},
		{"echo test", "allowedWithoutPermission", "allow"},
		{"git status", "allowedWithoutPermission", "allow"},
		{"npm install pkg", "allowedWithPermission", "allow"},
		{"rm file.txt", "allowedWithPermission", "allow"},
		{"curl https://api.example.com", "allowedWithPermission", "ask"},
		{"wget https://example.com/file", "allowedWithPermission", "ask"},
		{"python3 -c 'print(1)'", "allowedWithPermission", "ask"},
		{"npm run build", "allowedWithPermission", "ask"},
		{"sudo rm -rf /", "disabled", "exclude"},
		{"exec bash", "disabled", "exclude"},
		{"eval 'malicious code'", "disabled", "exclude"},
		{"rm -rf /", "disabled", "exclude"},
	}
	for _, tc := range cases {
		bashMock.mockReturnValue(tc.dynamicResult)
		if got := check(t, "Bash", map[string]any{"command": tc.command}, policies).Permission; string(got) != tc.expected {
			t.Errorf("command %q = %q, want %q", tc.command, got, tc.expected)
		}
	}
}

func TestDynamicEvaluationEdgeCases(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()

	bashMock.mockReturnValue("allowedWithPermission")
	result := check(t, "Read", map[string]any{"path": "/tmp/file.txt"}, []coreperm.ToolPermissionPolicy{{Tool: "Read", Permission: "allow"}})
	if result.Permission != "allow" {
		t.Errorf("Read = %q, want allow", result.Permission)
	}
	if bashMock.callCount() != 0 {
		t.Error("Read has no dynamic evaluation")
	}

	result = check(t, "Bash", map[string]any{"command": "echo test"}, []coreperm.ToolPermissionPolicy{})
	if result.Permission != "ask" {
		t.Errorf("no policy Bash = %q, want ask", result.Permission)
	}
	if call := bashMock.lastCall(); call.basePolicy != "allowedWithPermission" {
		t.Errorf("base policy = %q, want allowedWithPermission", call.basePolicy)
	}

	bashMock.mockReturnValue("allowedWithPermission")
	result = check(t, "Bash", map[string]any{}, []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}})
	if result.Permission != "allow" {
		t.Errorf("no-args Bash = %q, want allow", result.Permission)
	}
	if call := bashMock.lastCall(); call.basePolicy != "allowedWithoutPermission" {
		t.Errorf("base policy = %q, want allowedWithoutPermission", call.basePolicy)
	}

	bashMock.mockReturnValue("allowedWithoutPermission")
	policies := []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}}
	result = check(t, "Bash", map[string]any{"command": "ls"}, policies)
	if result.MatchedPolicy != &policies[0] {
		t.Errorf("matchedPolicy should point at the matched policy")
	}
}

// --- 危险 allow 前缀与破坏性命令 ---

func TestDangerousAllowPrefixesNarrowAllow(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()
	blanketAllow := []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}}

	result := check(t, "Bash", map[string]any{"command": "python3 -c 'print(1)'"}, blanketAllow)
	if result.Permission != "ask" || result.Reason != coreperm.DangerousAllowNotice {
		t.Errorf("python3 result = %#v", result)
	}
	if result.MatchedPolicy == nil || result.MatchedPolicy.Tool != "Bash" {
		t.Errorf("matched policy = %#v, want Bash", result.MatchedPolicy)
	}

	result = check(t, "Bash", map[string]any{"command": "python3 tool.py"}, []coreperm.ToolPermissionPolicy{{Tool: "Bash(python3*)", Permission: "allow"}})
	if result.Permission != "ask" || result.MatchedPolicy != nil {
		t.Errorf("python3 shape result = %#v", result)
	}

	for _, policies := range [][]coreperm.ToolPermissionPolicy{
		blanketAllow,
		{{Tool: "Bash(git*)", Permission: "allow"}},
		{{Tool: "Bash(git wipe)", Permission: "allow"}},
	} {
		r := check(t, "Bash", map[string]any{"command": "git wipe"}, policies)
		if r.Permission != "ask" || r.Reason != coreperm.GitAliasAllowNotice {
			t.Errorf("git wipe = %#v, want ask + GitAliasAllowNotice", r)
		}
	}
	if got := check(t, "Bash", map[string]any{"command": "git status"}, blanketAllow).Permission; got != "allow" {
		t.Errorf("git status = %q, want allow", got)
	}
	bypass := []coreperm.ToolPermissionPolicy{{Tool: "*", Permission: "allow", AllowUnsafeCalls: true}}
	if got := check(t, "Bash", map[string]any{"command": "git wipe"}, bypass).Permission; got != "allow" {
		t.Errorf("bypass git wipe = %q, want allow", got)
	}

	plain := check(t, "Bash", map[string]any{"command": "ls -la"}, blanketAllow)
	if plain.Permission != "allow" || plain.Reason != "" {
		t.Errorf("ls -la = %#v, want allow without reason", plain)
	}

	if got := check(t, "Bash", map[string]any{"command": "ls && python3 tool.py"}, blanketAllow).Permission; got != "ask" {
		t.Errorf("chain = %q, want ask", got)
	}

	envResult := check(t, "Bash", map[string]any{"command": "env python3 -c 'print(1)'"}, []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "ask", ReadOnlyAllow: true}})
	if envResult.Permission != "ask" || envResult.Reason != "" {
		t.Errorf("env result = %#v, want ask without reason", envResult)
	}

	if got := check(t, "Bash", map[string]any{"command": "python3 tool.py"}, bypass).Permission; got != "allow" {
		t.Errorf("bypass python3 = %q, want allow", got)
	}

	if got := check(t, "Search", map[string]any{"command": "python3 tool.py"}, []coreperm.ToolPermissionPolicy{{Tool: "Search", Permission: "allow"}}).Permission; got != "allow" {
		t.Errorf("Search = %q, want allow", got)
	}

	if got := check(t, "Bash", map[string]any{}, blanketAllow).Permission; got != "allow" {
		t.Errorf("Bash without command = %q, want allow", got)
	}
}

func TestDestructiveCommandGate(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()
	blanketAllow := []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}}

	destructive := []string{
		"git reset --hard",
		"git reset --hard HEAD~1",
		"git checkout -- src/app.ts",
		"git checkout .",
		"git clean -fd",
		"git restore src/app.ts",
		"git branch -D old-work",
		"git stash drop",
		"git push --force origin main",
		"git filter-branch --all",
		"rm -rf " + filepath.Join(os.TempDir(), "tnt-gate-outside"),
	}
	for _, command := range destructive {
		result := check(t, "Bash", map[string]any{"command": command}, blanketAllow)
		if result.Permission != "ask" || result.Reason != coreperm.DestructiveCommandNotice {
			t.Errorf("%q = %#v, want ask + DestructiveCommandNotice", command, result)
		}
		if result.MatchedPolicy == nil || result.MatchedPolicy.Tool != "Bash" {
			t.Errorf("%q matched policy = %#v, want Bash", command, result.MatchedPolicy)
		}
	}

	bypass := []coreperm.ToolPermissionPolicy{{Tool: "*", Permission: "allow", AllowUnsafeCalls: true}}
	if got := check(t, "Bash", map[string]any{"command": "git reset --hard"}, bypass).Permission; got != "allow" {
		t.Errorf("bypass reset = %q, want allow", got)
	}

	for _, command := range []string{
		"git status",
		"git add .",
		"npm install pkg",
		"rm -rf node_modules",
		"rm file.txt",
	} {
		if got := check(t, "Bash", map[string]any{"command": command}, blanketAllow).Permission; got != "allow" {
			t.Errorf("%q = %q, want allow", command, got)
		}
	}

	if got := check(t, "Search", map[string]any{"command": "git reset --hard"}, []coreperm.ToolPermissionPolicy{{Tool: "Search", Permission: "allow"}}).Permission; got != "allow" {
		t.Errorf("Search = %q, want allow", got)
	}
}

// --- 只读工具升级与文档/工作区限定 ---

func TestReadOnlyToolPolicyEscalation(t *testing.T) {
	setupMockToolCatalog(t)
	searchMock.mockReset()
	defer searchMock.mockReset()
	allowSearch := []coreperm.ToolPermissionPolicy{{Tool: "Search", Permission: "allow"}}

	searchMock.mockReturnValue("allowedWithPermission")
	result := check(t, "Search", map[string]any{"path": "/elsewhere"}, allowSearch)
	if result.Permission != "ask" || result.Reason != coreperm.ToolNarrowedAllowNotice {
		t.Errorf("outside search = %#v", result)
	}

	searchMock.mockReturnValue("allowedWithoutPermission")
	result = check(t, "Search", map[string]any{"path": "src"}, allowSearch)
	if result.Permission != "allow" || result.Reason != "" {
		t.Errorf("inside search = %#v", result)
	}

	searchMock.mockReturnValue("disabled")
	if got := check(t, "Search", map[string]any{"path": "/elsewhere"}, allowSearch).Permission; got != "exclude" {
		t.Errorf("disabled search = %q, want exclude", got)
	}

	searchMock.mockReturnValue("allowedWithPermission")
	if got := check(t, "Search", map[string]any{"path": "src"}, []coreperm.ToolPermissionPolicy{{Tool: "Search", Permission: "exclude"}}).Permission; got != "exclude" {
		t.Errorf("excluded search = %q, want exclude", got)
	}

	bypass := []coreperm.ToolPermissionPolicy{{Tool: "*", Permission: "allow", AllowUnsafeCalls: true}}
	if got := check(t, "Search", map[string]any{"path": "/elsewhere"}, bypass).Permission; got != "allow" {
		t.Errorf("bypass search = %q, want allow", got)
	}

	bashMock.mockReturnValue("allowedWithPermission")
	if got := check(t, "Bash", map[string]any{"command": "echo hello"}, []coreperm.ToolPermissionPolicy{{Tool: "Bash", Permission: "allow"}}).Permission; got != "allow" {
		t.Errorf("Bash = %q, want allow", got)
	}
}

func TestDocumentationOnlyPolicy(t *testing.T) {
	setupMockToolCatalog(t)
	permissions := []coreperm.ToolPermissionPolicy{
		{Tool: "Write", Permission: "allow", DocsOnly: true},
		{Tool: "Edit", Permission: "allow", DocsOnly: true},
		{Tool: "MultiEdit", Permission: "allow", DocsOnly: true},
		{Tool: "*", Permission: "ask"},
	}
	if got := check(t, "Write", map[string]any{"filepath": "docs/plan.md"}, permissions).Permission; got != "allow" {
		t.Errorf("doc write = %q, want allow", got)
	}
	source := check(t, "Edit", map[string]any{"file_path": "src/index.ts"}, permissions)
	if source.Permission != "exclude" || source.Reason != coreperm.DocumentOnlyModeDenial {
		t.Errorf("source edit = %#v", source)
	}
	if got := check(t, "MultiEdit", map[string]any{"file_path": "scripts/deploy.sh"}, permissions).Permission; got != "exclude" {
		t.Errorf("unknown extension = %q, want exclude", got)
	}
	if got := check(t, "Write", map[string]any{}, permissions).Permission; got != "allow" {
		t.Errorf("no path = %q, want allow", got)
	}
	unrecognised := check(t, "Write", map[string]any{"path": "docs/plan.md", "content": "x"}, permissions)
	if unrecognised.Permission != "exclude" || unrecognised.Reason != coreperm.DocumentOnlyModeDenial {
		t.Errorf("unrecognised key = %#v", unrecognised)
	}

	patchPolicies := []coreperm.ToolPermissionPolicy{{Tool: "ApplyPatch", Permission: "allow", DocsOnly: true}}
	checkPatch := func(patch string) coreperm.PermissionCheckResult {
		return check(t, "ApplyPatch", map[string]any{"patch": patch}, patchPolicies)
	}
	docsOnlyPatch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: docs/plan.md",
		"+# heading",
		"*** Add File: docs/notes.md",
		"+notes",
		"*** End Patch",
	}, "\n")
	if got := checkPatch(docsOnlyPatch).Permission; got != "allow" {
		t.Errorf("docs patch = %q, want allow", got)
	}
	mixedPatch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: docs/plan.md",
		"+# heading",
		"*** Update File: src/app.ts",
		"+export const x = 1;",
		"*** End Patch",
	}, "\n")
	mixed := checkPatch(mixedPatch)
	if mixed.Permission != "exclude" || mixed.Reason != coreperm.DocumentOnlyModeDenial {
		t.Errorf("mixed patch = %#v", mixed)
	}

	if got := check(t, "Write", map[string]any{"filepath": "src/index.ts"}, []coreperm.ToolPermissionPolicy{{Tool: "Write", Permission: "allow"}}).Permission; got != "allow" {
		t.Errorf("without docsOnly = %q, want allow", got)
	}
}

func TestWorkspaceOnlyPolicy(t *testing.T) {
	setupMockToolCatalog(t)
	permissions := []coreperm.ToolPermissionPolicy{
		{Tool: "Write", Permission: "allow", WorkspaceOnly: true},
		{Tool: "Edit", Permission: "allow", WorkspaceOnly: true},
		{Tool: "*", Permission: "ask"},
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(cwd, "..", "tnt-elsewhere", "notes.md")

	inside := check(t, "Write", map[string]any{"filepath": "docs/plan.md"}, permissions)
	if inside.Permission != "allow" || inside.Reason != "" {
		t.Errorf("inside = %#v", inside)
	}

	escalated := check(t, "Write", map[string]any{"filepath": outside, "content": "x"}, permissions)
	if escalated.Permission != "ask" {
		t.Errorf("outside = %q, want ask", escalated.Permission)
	}
	if !strings.Contains(escalated.Reason, "Outside the workspace") ||
		!strings.Contains(escalated.Reason, outside) ||
		!strings.Contains(escalated.Reason, coreperm.WorkspaceRoot()) {
		t.Errorf("reason = %q", escalated.Reason)
	}

	if got := check(t, "Edit", map[string]any{"file_path": outside}, permissions).Permission; got != "ask" {
		t.Errorf("file_path outside = %q, want ask", got)
	}

	if got := check(t, "Write", map[string]any{}, permissions).Permission; got != "allow" {
		t.Errorf("no path = %q, want allow", got)
	}

	outsideDir := t.TempDir()
	link := filepath.Join(cwd, ".tnt-write-link-test")
	if err := os.Symlink(outsideDir, link); err == nil {
		t.Cleanup(func() { os.Remove(link) })
		if got := check(t, "Write", map[string]any{"filepath": filepath.Join(link, "notes.md"), "content": "x"}, permissions).Permission; got != "ask" {
			t.Errorf("symlink write = %q, want ask", got)
		}
	}

	unnamed := check(t, "Write", map[string]any{"content": "x"}, permissions)
	if unnamed.Permission != "ask" || !strings.Contains(unnamed.Reason, "the path this call names") {
		t.Errorf("unnamed = %#v", unnamed)
	}

	patchPolicies := []coreperm.ToolPermissionPolicy{{Tool: "ApplyPatch", Permission: "allow", WorkspaceOnly: true}}
	outsidePatch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: docs/plan.md",
		"+# heading",
		"*** Update File: " + outside,
		"+x",
		"*** End Patch",
	}, "\n")
	patchResult := check(t, "ApplyPatch", map[string]any{"patch": outsidePatch}, patchPolicies)
	if patchResult.Permission != "ask" || !strings.Contains(patchResult.Reason, outside) {
		t.Errorf("outside patch = %#v", patchResult)
	}

	insidePatch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: docs/plan.md",
		"+# heading",
		"*** End Patch",
	}, "\n")
	if got := check(t, "ApplyPatch", map[string]any{"patch": insidePatch}, patchPolicies).Permission; got != "allow" {
		t.Errorf("inside patch = %q, want allow", got)
	}

	unreadable := check(t, "ApplyPatch", map[string]any{"patch": "not a patch"}, patchPolicies)
	if unreadable.Permission != "ask" || !strings.Contains(unreadable.Reason, "the path this call names") {
		t.Errorf("unreadable patch = %#v", unreadable)
	}

	if got := check(t, "Write", map[string]any{"filepath": outside}, []coreperm.ToolPermissionPolicy{{Tool: "Write", Permission: "allow"}}).Permission; got != "allow" {
		t.Errorf("without workspaceOnly = %q, want allow", got)
	}

	widened := []coreperm.ToolPermissionPolicy{
		{Tool: "Write", Permission: "allow"},
		{Tool: "Write", Permission: "allow", WorkspaceOnly: true},
	}
	if got := check(t, "Write", map[string]any{"filepath": outside}, widened).Permission; got != "allow" {
		t.Errorf("first match wins = %q, want allow", got)
	}
}

func TestRuleLayerHookAllowCannotBypass(t *testing.T) {
	setupMockToolCatalog(t)
	bashMock.mockReset()
	defer bashMock.mockReset()
	bashMock.mockImplementationEcho()

	deny := check(t, "Bash", map[string]any{"command": "rm -rf dist"}, []coreperm.ToolPermissionPolicy{
		{Tool: "Bash(rm -rf dist)", Permission: "exclude"},
		{Tool: "*", Permission: "allow"},
	})
	if deny.Permission != "exclude" {
		t.Errorf("deny rule = %q, want exclude", deny.Permission)
	}

	ask := check(t, "Bash", map[string]any{"command": "rm -rf dist"}, []coreperm.ToolPermissionPolicy{
		{Tool: "Bash(rm -rf dist)", Permission: "ask"},
		{Tool: "*", Permission: "allow"},
	})
	if ask.Permission != "ask" {
		t.Errorf("ask rule = %q, want ask", ask.Permission)
	}

	star := check(t, "Bash", map[string]any{"command": "ls -la"}, []coreperm.ToolPermissionPolicy{
		{Tool: "Bash(rm -rf dist)", Permission: "exclude"},
		{Tool: "*", Permission: "allow"},
	})
	if star.Permission != "allow" {
		t.Errorf("star allow = %q, want allow", star.Permission)
	}
}

func TestAttachmentStoreReadAllowlist(t *testing.T) {
	setupMockToolCatalog(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		dir = t.TempDir()
	}
	t.Setenv("TNT_ATTACHMENTS_DIR", dir)
	askAll := []coreperm.ToolPermissionPolicy{{Tool: "*", Permission: "ask"}}

	image := filepath.Join(dir, "ab", "abc.png")
	if got := check(t, "Read", map[string]any{"filepath": image}, askAll).Permission; got != "allow" {
		t.Errorf("attachment Read = %q, want allow", got)
	}
	if got := check(t, "Write", map[string]any{"filepath": image}, askAll).Permission; got != "ask" {
		t.Errorf("attachment Write = %q, want ask", got)
	}
	if got := check(t, "Read", map[string]any{"filepath": "/etc/passwd"}, askAll).Permission; got != "ask" {
		t.Errorf("Read outside = %q, want ask", got)
	}
	if got := check(t, "Read", map[string]any{"filepath": filepath.Join(dir, "..", "secret.png")}, askAll).Permission; got != "ask" {
		t.Errorf("Read traversal = %q, want ask", got)
	}
	if got := check(t, "Read", map[string]any{"filepath": image}, []coreperm.ToolPermissionPolicy{{Tool: "Read", Permission: "exclude"}}).Permission; got != "exclude" {
		t.Errorf("excluded Read = %q, want exclude", got)
	}
}

var _ = reflect.DeepEqual
