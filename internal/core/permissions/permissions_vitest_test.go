// 权限子系统综合测试：规则表示、引擎、设置仓库、shell 安全、路径解析与 auto 模式。
//
// 来源：core/permissions/permissions.vitest.ts
package permissions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func bash(command string) ToolCallRequest {
	return ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": command}}
}

func TestModeSingleSourceOfTruth(t *testing.T) {
	if len(PermissionModes) != 5 {
		t.Fatalf("expected 5 modes, got %d", len(PermissionModes))
	}
	foundDontAsk := false
	for _, mode := range PermissionModes {
		if mode == PermissionModeDontAsk {
			foundDontAsk = true
		}
	}
	if !foundDontAsk {
		t.Fatal("PERMISSION_MODES must contain dontAsk")
	}
	if len(GUIPermissionModes) != 4 {
		t.Fatalf("expected 4 GUI modes, got %d", len(GUIPermissionModes))
	}
	for _, mode := range GUIPermissionModes {
		if mode == PermissionModeDontAsk {
			t.Fatal("GUI modes must not contain dontAsk")
		}
	}
}

func TestRuleSingleRepresentationBashKeepsSegmentShape(t *testing.T) {
	flag := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &PermissionRuleLists{Allow: []string{"Bash(git status*)"}},
	})
	settingsPolicies := RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(git status*)"}}, nil)
	alwaysRule := requireRule(t, GeneratePolicyRule("Bash", map[string]any{"command": "git status"}))
	always := RuleListsToPolicies(PermissionRuleLists{Allow: []string{alwaysRule}}, nil)
	for _, policies := range [][]ToolPermissionPolicy{flag, settingsPolicies, always} {
		table := ToolPermissions{Policies: policies}
		if got := CheckToolPermission(bash("git status"), table, PermissionCheckContext{}).Permission; got != PermissionAllow {
			t.Fatalf("git status expected allow, got %s", got)
		}
		if got := CheckToolPermission(bash("git status --short"), table, PermissionCheckContext{}).Permission; got != PermissionAllow {
			t.Fatalf("git status --short expected allow, got %s", got)
		}
		for _, command := range []string{"git status && rm -rf /", "git status $(evil)", "git push"} {
			if got := CheckToolPermission(bash(command), table, PermissionCheckContext{}).Permission; got == PermissionAllow {
				t.Fatalf("%s must not be allowed", command)
			}
		}
	}
	ls := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(ls*)"}}, nil)}
	if got := CheckToolPermission(bash("lsvirtual"), ls, PermissionCheckContext{}).Permission; got == PermissionAllow {
		t.Fatal("lsvirtual must not match ls*")
	}
}

func requireRule(t *testing.T, rule *string) string {
	t.Helper()
	if rule == nil {
		t.Fatal("expected a generated rule")
	}
	return *rule
}

func TestRuleSingleRepresentationLegacyArgumentMatchesBash(t *testing.T) {
	policies := []ToolPermissionPolicy{{
		Tool:            "Bash",
		Permission:      PermissionAllow,
		ArgumentMatches: map[string]any{"command": "git status*"},
	}}
	table := ToolPermissions{Policies: policies}
	if got := CheckToolPermission(bash("git status"), table, PermissionCheckContext{}).Permission; got != PermissionAllow {
		t.Fatalf("expected allow, got %s", got)
	}
	if got := CheckToolPermission(bash("git status && rm x"), table, PermissionCheckContext{}).Permission; got == PermissionAllow {
		t.Fatal("chained command must not be allowed by legacy argumentMatches")
	}
}

func TestRuleSingleRepresentationPathRulesUseToolKeys(t *testing.T) {
	writeRule, err := ParseToolPattern("Write(src/**)", PermissionExclude)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(writeRule.ArgumentMatches, map[string]any{"filepath": "src/**"}) {
		t.Fatalf("unexpected Write matches: %v", writeRule.ArgumentMatches)
	}
	editRule, _ := ParseToolPattern("Edit(src/**)", PermissionExclude)
	if !reflect.DeepEqual(editRule.ArgumentMatches, map[string]any{"file_path": "src/**"}) {
		t.Fatalf("unexpected Edit matches: %v", editRule.ArgumentMatches)
	}
	policies := RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Write(src/**)"}}, nil)
	table := ToolPermissions{Policies: policies}
	if got := CheckToolPermission(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/a.ts", "content": "x"}}, table, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("expected exclude, got %s", got)
	}
	if got := CheckToolPermission(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "docs/a.md", "content": "x"}}, table, PermissionCheckContext{}).Permission; got == PermissionExclude {
		t.Fatal("docs write must not be excluded")
	}
}

type testRuleRepo struct {
	load     func() []ToolPermissionPolicy
	appended *[]string
}

func (r *testRuleRepo) LoadPolicies() []ToolPermissionPolicy { return r.load() }
func (r *testRuleRepo) AppendAllowRule(rule string) error {
	if r.appended != nil {
		*r.appended = append(*r.appended, rule)
	}
	return nil
}

func TestPermissionEngineReloadKeepsFlagOverrides(t *testing.T) {
	settingsPolicies := RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(git status*)"}}, nil)
	repo := &testRuleRepo{load: func() []ToolPermissionPolicy { return settingsPolicies }}
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:           PermissionModeDefault,
		FlagOverrides:  PermissionFlagOverrides{Exclude: []string{"Bash(rm*)"}},
		RuleRepository: repo,
	})
	if got := engine.Check(bash("git status")).Permission; got != PermissionAllow {
		t.Fatalf("git status expected allow, got %s", got)
	}
	settingsPolicies = RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(git status*)"}}, nil)
	engine.Reload()
	if got := engine.Check(bash("git status")).Permission; got != PermissionExclude {
		t.Fatalf("git status expected exclude after reload, got %s", got)
	}
	if got := engine.Check(bash("rm x")).Permission; got != PermissionExclude {
		t.Fatalf("flag exclude must survive reload, got %s", got)
	}
}

func TestPermissionEngineSwitchModeResetsDenialStreak(t *testing.T) {
	engine := NewPermissionEngine(PermissionEngineOptions{Mode: PermissionModeDefault})
	engine.DenialTracker.NoteDenial()
	engine.SwitchMode(PermissionModePlan)
	if engine.DenialTracker.Snapshot().Consecutive != 0 {
		t.Fatal("denial streak must reset on mode switch")
	}
	if got := engine.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got != PermissionExclude {
		t.Fatalf("plan mode write expected exclude, got %s", got)
	}
	engine.SwitchMode(PermissionModeDefault)
	if got := engine.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got == PermissionExclude {
		t.Fatal("default mode write must not be excluded")
	}
}

func TestPermissionEngineAbsoluteModesIgnoreOverlayWidening(t *testing.T) {
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:            PermissionModePlan,
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "Write", Permission: PermissionAllow}},
	})
	if got := engine.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got != PermissionExclude {
		t.Fatalf("plan overlay widening must not apply, got %s", got)
	}
	engine.SwitchMode(PermissionModeDontAsk)
	if got := engine.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got != PermissionExclude {
		t.Fatalf("dontAsk write expected exclude, got %s", got)
	}
	if got := engine.Check(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got != PermissionAllow {
		t.Fatalf("dontAsk read expected allow, got %s", got)
	}
}

func TestPermissionEngineInstancesDoNotShareState(t *testing.T) {
	a := NewPermissionEngine(PermissionEngineOptions{SessionID: "a", Mode: PermissionModeDefault})
	b := NewPermissionEngine(PermissionEngineOptions{SessionID: "b", Mode: PermissionModeDefault})
	a.Approvals.Remember("Bash", map[string]any{"command": "git status"}, "")
	if !a.Approvals.Has("Bash", map[string]any{"command": "git status"}, "") {
		t.Fatal("engine a should remember approval")
	}
	if b.Approvals.Has("Bash", map[string]any{"command": "git status"}, "") {
		t.Fatal("engine b must not share approvals")
	}
	a.DenialTracker.NoteDenial()
	if b.DenialTracker.Snapshot().Consecutive != 0 {
		t.Fatal("engine b must not share denial tracker")
	}
}

func TestPermissionEngineAuthorizeAlwaysPersistsAndDenyStop(t *testing.T) {
	appended := []string{}
	repo := &testRuleRepo{
		load: func() []ToolPermissionPolicy {
			return RuleListsToPolicies(PermissionRuleLists{Allow: appended}, nil)
		},
		appended: &appended,
	}
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:           PermissionModeDefault,
		RuleRepository: repo,
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			return PermissionRequestResult{Approved: true, Decision: PermissionDecisionAlways}
		},
	})
	result := engine.Authorize(bash("npm install"), AuthorizeOptions{})
	if !result.Approved {
		t.Fatal("expected approval")
	}
	if !reflect.DeepEqual(appended, []string{"Bash(npm install*)"}) {
		t.Fatalf("unexpected appended rules: %v", appended)
	}
	if got := engine.Check(bash("npm install --save")).Permission; got != PermissionAllow {
		t.Fatalf("persisted rule expected allow, got %s", got)
	}
	if got := engine.Check(bash("npm install && rm x")).Permission; got == PermissionAllow {
		t.Fatal("chained command must not ride the persisted rule")
	}

	stopper := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			return PermissionRequestResult{Approved: false, Decision: PermissionDecisionDenyStop, StopStream: true}
		},
	})
	denied := stopper.Authorize(bash("git push"), AuthorizeOptions{})
	if denied.Approved || !denied.StopStream {
		t.Fatalf("unexpected denyStop result: %+v", denied)
	}
}

func TestPermissionEngineDualHostParity(t *testing.T) {
	repo := &testRuleRepo{load: func() []ToolPermissionPolicy {
		return RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(git status*)"}}, nil)
	}}
	cli := NewPermissionEngine(PermissionEngineOptions{Mode: PermissionModeAuto, RuleRepository: repo})
	gui := NewPermissionEngine(PermissionEngineOptions{
		Mode:            PermissionModeAuto,
		RuleRepository:  repo,
		Boundary:        NewWorkspaceBoundary(mustGetwd(t)),
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "Bash", Permission: PermissionAsk}},
	})
	for _, command := range []string{"git status", "git status && rm x", "git push"} {
		if gui.Check(bash(command)).Permission != cli.Check(bash(command)).Permission {
			t.Fatalf("verdicts differ for %q", command)
		}
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

func TestToolPermissionManagerAbortAndCancelAll(t *testing.T) {
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	requested := make(chan string, 1)
	manager.On("permissionRequested", func(payload map[string]any) {
		requested <- payload["requestId"].(string)
	})
	resultCh := make(chan PermissionRequestResult, 1)
	go func() {
		resultCh <- manager.RequestPermission(bash("git push"), 60_000, PermissionRequestOptions{Context: ctx})
	}()
	<-requested
	cancel()
	if result := <-resultCh; !result.Aborted {
		t.Fatalf("expected aborted result, got %+v", result)
	}

	id, pending := startPermissionRequest(t, manager, bash("git push"), 60_000, PermissionRequestOptions{})
	_ = id
	manager.CancelAll("aborted")
	if result := <-pending; result.Approved {
		t.Fatalf("cancelled request must be refused: %+v", result)
	}
}

func TestToolPermissionManagerTimeoutEmitsResolved(t *testing.T) {
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	resolved := []map[string]any{}
	manager.On("permissionResponse", func(payload map[string]any) {
		resolved = append(resolved, payload)
	})
	result := manager.RequestPermission(bash("git push"), 10, PermissionRequestOptions{})
	if !result.TimedOut {
		t.Fatalf("expected timeout result, got %+v", result)
	}
	if len(resolved) != 1 {
		t.Fatalf("expected 1 permissionResponse event, got %d", len(resolved))
	}
}

func TestSettingsRuleRepositoryAppendAllowRuleWritesUserLayer(t *testing.T) {
	root := t.TempDir()
	globalDir := filepath.Join(root, "global")
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	service := settings.NewSettingsService(settings.SettingsServiceOptions{HomeDir: root, GlobalDir: globalDir, Cwd: cwd})
	repo := NewSettingsRuleRepository(SettingsRuleRepositoryOptions{Service: service, GlobalDir: globalDir})
	if err := repo.AppendAllowRule("Bash(git status*)"); err != nil {
		t.Fatal(err)
	}
	policies := repo.LoadPolicies()
	table := ToolPermissions{Policies: policies}
	if got := CheckToolPermission(bash("git status"), table, PermissionCheckContext{}).Permission; got != PermissionAllow {
		t.Fatalf("git status expected allow, got %s", got)
	}
	if got := CheckToolPermission(bash("git status && rm x"), table, PermissionCheckContext{}).Permission; got == PermissionAllow {
		t.Fatal("chained command must not be allowed")
	}
	if _, err := os.Stat(filepath.Join(cwd, ".tnt", "settings.json")); err == nil {
		t.Fatal("append must not create project-layer settings")
	}
}

func TestReadOnlyCommandBypassTables(t *testing.T) {
	notReadOnly := []string{
		"env rm -rf x", "env FOO=1 rm x", `echo "$(rm -rf x)"`, "echo `rm x`", `echo "${HOME}"`,
		"rg --pre 'rm x' pattern", "rg --pre=evil pattern", "rg -z pattern", "fd -x rm {}",
		"fd -X rm", "fd --exec rm", "sed -n '1e rm x' file", "sed 's/a/b/e' file",
		"sed -n 'w out' file", "sed 's/a/b/w out' file", "sed -i 's/a/b/' file", "sed -f script.sed file",
		"tree -o out.txt", "git grep --open-files-in-pager=evil pattern", "git grep -Oevil pattern",
		"git log --ext-diff", "git diff --output=out.patch", "ls > out.txt", "ls >> ~/.bashrc",
		"cat file > out", "git status > ~/.bashrc", "/bin/rm x", "./ls", "/tmp/ls", "FOO=1 rm x",
		"LD_PRELOAD=/evil.so ls", "PAGER=evil git log", "bash -c 'ls'", "less file", "more file",
		"uniq in out", "hostname evil", "date -s tomorrow", "git branch -D feature", "git tag -d v1",
		"git remote add origin https://example.com", "git config user.name evil",
		"sort --compress-program=evil file", "cloc --out=report.txt .", "file -C -m magic",
		"find . -exec rm {} +", "ls && rm x", "ls | tee out",
	}
	for _, command := range notReadOnly {
		if IsReadOnlyCommand(command) {
			t.Errorf("expected not read-only: %s", command)
		}
	}
	readOnly := []string{
		"ls -la", "git status --short", "git log --oneline -5", "git branch", "git branch -a",
		"git tag -l", "git remote -v", "git config --get user.name", "grep -rn pattern src",
		"rg pattern src", "fd pattern", "sed -n '1,10p' file", "echo 'a > b'", `echo "hello"`,
		"cat file", "FOO=1 ls", "/usr/bin/ls -la", "date +%Y-%m-%d", "hostname -f",
		"uniq -c file", "tree -L 2", "npm ls --depth=0",
	}
	for _, command := range readOnly {
		if !IsReadOnlyCommand(command) {
			t.Errorf("expected read-only: %s", command)
		}
	}
}

func TestDenyMatchingCannotBeSpelledAround(t *testing.T) {
	denyRm := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(rm*)"}}, nil)}
	denied := []string{
		"rm x", "rm -rf /", "/bin/rm x", "FOO=1 rm x", "env rm x", "env FOO=1 rm x",
		"command rm x", "timeout 5 rm x", "sudo rm x", "bash -c 'rm x'", `bash -c "rm x"`,
		"sh -c 'ls && rm x'", "eval rm x", `echo "$(rm x)"`, "echo `rm x`", "ls && rm x", "xargs rm",
	}
	for _, command := range denied {
		if got := CheckToolPermission(bash(command), denyRm, PermissionCheckContext{}).Permission; got != PermissionExclude {
			t.Errorf("Bash(rm*) should deny %q, got %s", command, got)
		}
	}
	for _, command := range []string{"rmdir x", "ls rm"} {
		if got := CheckToolPermission(bash(command), denyRm, PermissionCheckContext{}).Permission; got == PermissionExclude {
			t.Errorf("Bash(rm*) must not deny %q", command)
		}
	}
}

func TestAllowRulesRedirectionAndWordBoundary(t *testing.T) {
	allowStatus := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(git status*)"}}, nil)}
	for _, command := range []string{"git status > ~/.bashrc", "git status >> out", "git status 2> err", "git status-xxx"} {
		if got := CheckToolPermission(bash(command), allowStatus, PermissionCheckContext{}).Permission; got == PermissionAllow {
			t.Errorf("%q must not be allowed", command)
		}
	}
	for _, command := range []string{"git status", "git status --short"} {
		if got := CheckToolPermission(bash(command), allowStatus, PermissionCheckContext{}).Permission; got != PermissionAllow {
			t.Errorf("%q expected allow, got %s", command, got)
		}
	}
}

func TestReadOnlyCommandRoundTwoBypasses(t *testing.T) {
	notReadOnly := []string{
		"sed -n '1!e echo hi' file", "sed -n '1!w /tmp/x' file", "sed 's/a/echo hi/eg' file",
		"sed 's/a/b/ge' file", "sed -n '/x/!e echo hi' file", "sed '1,2e echo hi' file",
		"sed -e 'p' -e 'e echo hi' file", "sed 'y/a/b/;e echo hi' file",
		"sed --expression='e echo hi' file", "sed -ne 'e echo hi' file", "sed '1a hello' file",
		"sed -n '1r /etc/passwd' file", "uniq -- - out", "uniq - out", "uniq -- in out",
		"uniq -c -- - out", "RIPGREP_CONFIG_PATH=/tmp/evil rg x", "HOME=/tmp/evil git log",
		"HOME=/tmp/evil ls", "XDG_CONFIG_HOME=/tmp/evil rg x", "XDG_DATA_HOME=/tmp/evil git log",
		"PERL5LIB=/tmp/evil cloc .", "NODE_PATH=/tmp/evil npm ls",
		"SSLKEYLOGFILE=/tmp/keys git ls-remote origin", "GNUPGHOME=/tmp/evil git log",
		"hostname -F/etc/hostname", "hostname -F /etc/hostname", "hostname --file=/etc/hostname",
		"hostname -- evil", "hostname -b",
	}
	for _, command := range notReadOnly {
		if IsReadOnlyCommand(command) {
			t.Errorf("expected not read-only: %s", command)
		}
	}
	readOnly := []string{
		"sed 's/a/b/g' file", "sed -n '/pattern/p' file", "sed '/pattern/d' file",
		"sed -n '2,5!p' file", "sed -n '1!d' file", "sed -e 's/a/b/' -e 's/c/d/' file",
		"sed -n '$p' file", "sed 'y/abc/xyz/' file", "sed -E 's/(a|b)/c/' file",
		"uniq -- file", "uniq -c -", "uniq -f 2 file", "uniq --skip-fields=2 file",
		"hostname", "hostname --fqdn", "TZ=UTC date", "LANG=C ls",
	}
	for _, command := range readOnly {
		if !IsReadOnlyCommand(command) {
			t.Errorf("expected read-only: %s", command)
		}
	}
}

func TestDenyMatchesWrappersWithArguments(t *testing.T) {
	denyRm := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(rm*)"}}, nil)}
	denied := []string{
		"env -u X rm x", "env --unset X rm x", "env --unset=X rm x", "env -uX rm x",
		"env -C /tmp rm x", "env --chdir=/tmp rm x", "env -S 'rm x'", "env -S 'FOO=1 rm x'",
		"nice -n 5 rm x", "nice --adjustment=5 rm x", "nice -5 rm x", "sudo -u user rm x",
		"sudo --user=user rm x", "sudo -uuser rm x", "sudo -E -u user rm x", "sudo -Eu user rm x",
		"doas -u user rm x", "timeout -k 5 10 rm x", "timeout --signal=KILL 5 rm x",
		"xargs -n 1 rm", "xargs -I{} rm {}", "stdbuf -oL rm x", "stdbuf -o L rm x",
		`\rm x`, `r\m x`, "rm${IFS}-rf x", "rm$IFS-rf x", "sudo env -u X nice -n 5 rm x",
		"command -p rm x", "exec -a foo rm x", "watch -n 1 rm x", "find . -exec rm {} +",
		"busybox rm x", "{ rm x; }", "(rm x)", "if true; then rm x; fi",
	}
	for _, command := range denied {
		if got := CheckToolPermission(bash(command), denyRm, PermissionCheckContext{}).Permission; got != PermissionExclude {
			t.Errorf("Bash(rm*) should deny %q, got %s", command, got)
		}
	}
	for _, command := range []string{"env -u X ls rm", "nice -n 5 ls", "sudo -u user ls rm", "env -u X rmdir x"} {
		if got := CheckToolPermission(bash(command), denyRm, PermissionCheckContext{}).Permission; got == PermissionExclude {
			t.Errorf("Bash(rm*) must not deny %q", command)
		}
	}
}

func TestOverlayVsDenyAndGUIDisable(t *testing.T) {
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		RuleRepository: &testRuleRepo{load: func() []ToolPermissionPolicy {
			return RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash"}}, nil)
		}},
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "Bash", Permission: PermissionAllow}},
	})
	if got := engine.Check(bash("ls")).Permission; got != PermissionExclude {
		t.Fatalf("overlay allow must not override bare deny, got %s", got)
	}

	shapeDeny := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		RuleRepository: &testRuleRepo{load: func() []ToolPermissionPolicy {
			return RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(rm*)"}}, nil)
		}},
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "Bash", Permission: PermissionAllow}},
	})
	for _, command := range []string{"rm x", "/bin/rm x"} {
		if got := shapeDeny.Check(bash(command)).Permission; got != PermissionExclude {
			t.Fatalf("shape deny must win for %q, got %s", command, got)
		}
	}

	disabled := NewPermissionEngine(PermissionEngineOptions{
		Mode:            PermissionModeDefault,
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "Bash", Permission: PermissionExclude}},
	})
	for _, command := range []string{"ls -la", "git status"} {
		if got := disabled.Check(bash(command)).Permission; got != PermissionExclude {
			t.Fatalf("GUI-disabled Bash must stay disabled for %q, got %s", command, got)
		}
	}

	table := ToolPermissions{Policies: []ToolPermissionPolicy{{Tool: "Bash", Permission: PermissionExclude, ReadOnlyAllow: true}}}
	if got := CheckToolPermission(bash("ls"), table, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("exclude verdict must be final, got %s", got)
	}
}

func TestDenySurvivesAbsoluteModes(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionModePlan, PermissionModeDontAsk, PermissionModeBypassPermissions} {
		engine := NewPermissionEngine(PermissionEngineOptions{
			Mode: mode,
			RuleRepository: &testRuleRepo{load: func() []ToolPermissionPolicy {
				return RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(rm*)", "Write(secret/**)"}}, nil)
			}},
		})
		if got := engine.Check(bash("rm x")).Permission; got != PermissionExclude {
			t.Fatalf("%s: Bash(rm*) deny expected exclude, got %s", mode, got)
		}
		if got := engine.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "secret/a.txt"}}).Permission; got != PermissionExclude {
			t.Fatalf("%s: Write secret deny expected exclude, got %s", mode, got)
		}
	}

	plan := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModePlan,
		RuleRepository: &testRuleRepo{load: func() []ToolPermissionPolicy {
			return RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Write"}}, nil)
		}},
	})
	if got := plan.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "a.ts"}}).Permission; got != PermissionExclude {
		t.Fatalf("settings allow must not widen plan mode, got %s", got)
	}
}

func TestAlwaysRuleGenerationNotOverBroad(t *testing.T) {
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"command": "git -C repo status"}, "Bash(git -C repo status)"},
		{map[string]any{"command": "git status"}, "Bash(git status*)"},
		{map[string]any{"command": "ls -la"}, "Bash(ls*)"},
		{map[string]any{"command": "ls > out"}, "Bash(ls > out)"},
		{map[string]any{"command": "FOO=1 ls"}, "Bash(FOO=1 ls)"},
	}
	for _, tc := range cases {
		if got := requireRule(t, GeneratePolicyRule("Bash", tc.args)); got != tc.want {
			t.Errorf("Bash %v: got %q want %q", tc.args, got, tc.want)
		}
	}

	writeRule := requireRule(t, GeneratePolicyRule("Write", map[string]any{"filepath": "src/a.ts"}))
	if writeRule != "Write(src/a.ts)" {
		t.Fatalf("unexpected Write rule: %q", writeRule)
	}
	if got := requireRule(t, GeneratePolicyRule("Edit", map[string]any{"file_path": "src/a.ts"})); got != "Edit(src/a.ts)" {
		t.Fatalf("unexpected Edit rule: %q", got)
	}
	if got := requireRule(t, GeneratePolicyRule("Fetch", map[string]any{"url": "https://example.com/x"})); got != "Fetch(https://example.com/x)" {
		t.Fatalf("unexpected Fetch rule: %q", got)
	}
	policies := RuleListsToPolicies(PermissionRuleLists{Allow: []string{writeRule}}, nil)
	table := ToolPermissions{Policies: policies}
	if got := CheckToolPermission(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/a.ts"}}, table, PermissionCheckContext{}).Permission; got != PermissionAllow {
		t.Fatalf("approved path expected allow, got %s", got)
	}
	if got := CheckToolPermission(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/b.ts"}}, table, PermissionCheckContext{}).Permission; got == PermissionAllow {
		t.Fatal("different path must not be allowed")
	}
}

func TestSettingsRulesAlwaysOnMalformedSettings(t *testing.T) {
	root := t.TempDir()
	globalDir := filepath.Join(root, "global")
	cwd := filepath.Join(root, "project")
	_ = os.MkdirAll(globalDir, 0o755)
	_ = os.MkdirAll(cwd, 0o755)
	file := filepath.Join(globalDir, "settings.json")
	broken := "{ broken, keep all my settings"
	if err := os.WriteFile(file, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	service := settings.NewSettingsService(settings.SettingsServiceOptions{HomeDir: root, GlobalDir: globalDir, Cwd: cwd})
	repo := NewSettingsRuleRepository(SettingsRuleRepositoryOptions{Service: service, GlobalDir: globalDir})
	if err := repo.AppendAllowRule("Bash(ls*)"); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("expected malformed error, got %v", err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != broken {
		t.Fatalf("malformed file must be preserved, got %q", string(data))
	}
}

func TestSettingsRulesRefuseNonArrayAllowList(t *testing.T) {
	root := t.TempDir()
	globalDir := filepath.Join(root, "global")
	cwd := filepath.Join(root, "project")
	_ = os.MkdirAll(globalDir, 0o755)
	_ = os.MkdirAll(cwd, 0o755)
	file := filepath.Join(globalDir, "settings.json")
	encoded, _ := json.Marshal(map[string]any{
		"language":    "en",
		"permissions": map[string]any{"allow": "Read", "deny": []string{"Bash(rm*)"}},
	})
	if err := os.WriteFile(file, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	service := settings.NewSettingsService(settings.SettingsServiceOptions{HomeDir: root, GlobalDir: globalDir, Cwd: cwd})
	repo := NewSettingsRuleRepository(SettingsRuleRepositoryOptions{Service: service, GlobalDir: globalDir})
	if err := repo.AppendAllowRule("Bash(ls*)"); err == nil || !strings.Contains(err.Error(), "not an array of strings") {
		t.Fatalf("expected allow-shape error, got %v", err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != string(encoded) {
		t.Fatalf("original file must be preserved, got %q", string(data))
	}
}

func TestEngineMapEviction(t *testing.T) {
	engines := NewPermissionEngineMap()
	for _, id := range []string{"a", "b", "c", "d"} {
		engines.Set(id, NewPermissionEngine(PermissionEngineOptions{SessionID: id, Mode: PermissionModeDefault}))
	}
	evicted := EvictStalePermissionEngines(engines, 2, func(id string) bool { return id == "a" })
	if !reflect.DeepEqual(evicted, []string{"b", "c"}) {
		t.Fatalf("unexpected evicted: %v", evicted)
	}
	if !reflect.DeepEqual(engines.Keys(), []string{"a", "d"}) {
		t.Fatalf("unexpected remaining: %v", engines.Keys())
	}
}

func TestAllowShapesCannotApproveIndirectExecution(t *testing.T) {
	blocked := [][2]string{
		{"find . -exec touch /tmp/PWNED {} +", "find .*"},
		{"find . -exec touch /tmp/PWNED {} +", "find*"},
		{"find . -delete", "find*"},
		{"find . -fprint /tmp/x", "find*"},
		{"/usr/bin/find . -exec rm {} +", "find*"},
		{"env find . -exec rm {} +", "env*"},
		{"sed -n '1w /tmp/PWNED' file", "sed*"},
		{"sed -n '1e rm x' file", "sed*"},
		{"sed -n 's/a/b/e' file", "sed*"},
		{"sed -i 's/a/b/' file", "sed*"},
		{"sort --out=/tmp/x f", "sort*"},
		{"sort --o=/tmp/x f", "sort*"},
		{"sort -o /tmp/x f", "sort*"},
		{"sort --compress-program=evil f", "sort*"},
		{"fd . -x touch /tmp/PWNED", "fd*"},
		{"fd --exec rm", "fd*"},
		{"git stash push -m list", "git stash*"},
		{"git stash", "git stash*"},
		{"git stash pop", "git stash*"},
		{"git worktree add list", "git worktree*"},
		{"git worktree remove list", "git worktree*"},
		{"git log --upload-pack=evil", "git log*"},
		{"git log --output=/tmp/x", "git log*"},
		{"git branch -D feature", "git branch*"},
		{"git config user.name evil", "git config*"},
		{"git remote add origin url", "git remote*"},
		{"git -c core.pager=evil log", "git*"},
		{"git fetch --upload-pack=evil origin", "git fetch*"},
		{"git clone ext::sh -c id", "git clone*"},
		{"awk 'BEGIN{system(\"id\")}' f", "awk*"},
		{"gawk '{print > \"/tmp/x\"}' f", "gawk*"},
		{"perl -e 'unlink q(x)'", "perl*"},
		{"xargs rm", "xargs*"},
		{"rg --pre evil pattern", "rg*"},
		{"uniq in /tmp/out", "uniq*"},
		{"hostname evilname", "hostname*"},
		{"tar --checkpoint-action=exec=evil -cf x.tar .", "tar*"},
		{"LD_PRELOAD=evil ls", "LD_PRELOAD=evil ls*"},
	}
	for _, pair := range blocked {
		if BashCommandMatches(pair[0], pair[1]) {
			t.Errorf("shape %s must not cover: %s", pair[1], pair[0])
		}
	}
	covered := [][2]string{
		{"find . -name '*.ts' -type f", "find*"},
		{"fd pattern src", "fd*"},
		{"sed -n '1,5p' file", "sed*"},
		{"sort -r f", "sort*"},
		{"git stash list", "git stash*"},
		{"git stash show -p", "git stash*"},
		{"git worktree list --porcelain", "git worktree*"},
		{"git branch -a", "git branch*"},
		{"git config --get user.name", "git config*"},
		{"git config --global --get user.name", "git config*"},
		{"git remote -v", "git remote*"},
		{"git log --oneline -5", "git log*"},
		{"git status --short", "git status*"},
		{"git commit -m x", "git commit*"},
		{"rg -n pattern src", "rg*"},
		{"ls -la", "ls*"},
	}
	for _, pair := range covered {
		if !BashCommandMatches(pair[0], pair[1]) {
			t.Errorf("shape %s should cover: %s", pair[1], pair[0])
		}
	}
	if !BashCommandMatches("find . -exec touch /tmp/x {} +", "find . -exec touch /tmp/x {} +") {
		t.Error("exact-line rule must cover screened command")
	}
	if !BashCommandMatches("git stash push -m list", "git stash push -m list") {
		t.Error("exact-line rule must cover git stash push")
	}

	if IsReadOnlyCommand("git stash push -m list") || IsReadOnlyCommand("git worktree add list") ||
		IsReadOnlyCommand("git log --upload-pack=evil") || IsReadOnlyCommand("sort --out=/tmp/x f") {
		t.Error("mixed git forms must not be read-only")
	}
	if !IsReadOnlyCommand("git stash list") || !IsReadOnlyCommand("git worktree list") {
		t.Error("read forms should be read-only")
	}

	for _, tc := range []struct{ command, want string }{
		{"find . -exec rm {} +", "Bash(find . -exec rm {} +)"},
		{"sed -n '1w /tmp/x' f", "Bash(sed -n '1w /tmp/x' f)"},
		{"git stash push", "Bash(git stash push)"},
	} {
		if got := requireRule(t, GeneratePolicyRule("Bash", map[string]any{"command": tc.command})); got != tc.want {
			t.Errorf("Always for %q: got %q want %q", tc.command, got, tc.want)
		}
	}
}

func TestEscapedQuotesCannotHideRedirection(t *testing.T) {
	if !HasRedirection(`git status \" > /tmp/PWNED`) {
		t.Error("escaped quote must not hide redirection")
	}
	if BashCommandMatches(`git status \" > /tmp/PWNED`, "git status*") {
		t.Error("shape rule must not cover escaped-quote redirection")
	}
	table := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Allow: []string{"Bash(git status*)"}}, nil)}
	if got := CheckToolPermission(bash(`git status \" > /tmp/PWNED`), table, PermissionCheckContext{}).Permission; got == PermissionAllow {
		t.Error("allow rule must not cover redirected command")
	}

	for _, command := range []string{`echo "a > b"`, `echo 'a > b'`, `echo $'a>b'`, `echo \> not-a-redirection`, `git status # > /tmp/x`} {
		if HasRedirection(command) {
			t.Errorf("expected no redirection: %s", command)
		}
	}
	if !HasRedirection(`echo $'\x3e' > /tmp/x`) || !HasRedirection(`echo $'a\'b' > /tmp/x`) {
		t.Error("ANSI-C quoting must end where the shell ends it")
	}
	if !HasRedirection(`echo "abc > /tmp/x`) {
		t.Error("unterminated quote must fail closed")
	}
	segments := CommandSegments(`echo "a; rm x"`)
	if len(segments) != 1 || segments[0] != `echo "a; rm x"` {
		t.Errorf("unexpected segments: %v", segments)
	}
	segments = CommandSegments("cat <(rm x; ls)")
	if len(segments) != 1 || segments[0] != "cat <(rm x; ls)" {
		t.Errorf("unexpected substitution segments: %v", segments)
	}
	segments = CommandSegments("ls 2>&1")
	if len(segments) != 1 || segments[0] != "ls 2>&1" {
		t.Errorf("unexpected redirection segments: %v", segments)
	}
	segments = CommandSegments("ls # rm x\npwd")
	if !reflect.DeepEqual(segments, []string{"ls", "pwd"}) {
		t.Errorf("unexpected comment segments: %v", segments)
	}
}

func TestDenySeesProcessSubstitution(t *testing.T) {
	denied := []string{
		"cat <(rm x)", "tee >(rm x)", "diff <(ls) <(rm x)", "cat <(cat <(rm x))",
		"source <(rm x)", "bash -c 'cat <(rm x)'", "cat <(ls; rm x)", `echo "$(cat <(rm x))"`,
		"if rm x; then echo hi; fi", "f() { rm x; }",
	}
	denyRm := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"Bash(rm*)"}}, nil)}
	for _, command := range denied {
		if !BashCommandMatchesAnySegment(command, "rm*") {
			t.Errorf("BashCommandMatchesAnySegment should deny %q", command)
		}
		if got := CheckToolPermission(bash(command), denyRm, PermissionCheckContext{}).Permission; got != PermissionExclude {
			t.Errorf("Bash(rm*) should deny %q, got %s", command, got)
		}
	}
	inert := []string{
		"echo '<(rm x)'", "echo '$(rm x)'", `echo "<(rm x)"`, "cat <(ls)", "diff <(ls) <(pwd)",
	}
	for _, command := range inert {
		if BashCommandMatchesAnySegment(command, "rm*") {
			t.Errorf("inert text must not be denied: %q", command)
		}
	}
}

func pathTestFixture(t *testing.T) (root, outside string, boundary *WorkspaceBoundary) {
	t.Helper()
	root = t.TempDir()
	outside = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "src", "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "not-yet.txt"), filepath.Join(root, "src", "dangling.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	return root, outside, NewWorkspaceBoundary(root)
}

func TestPathRulesMatchResolvedLocations(t *testing.T) {
	root, _, boundary := pathTestFixture(t)
	match := func(candidate, pattern string) bool {
		return MatchesArguments(
			map[string]any{"filepath": candidate},
			map[string]any{"filepath": pattern},
			PermissionAllow,
			MatchesArgumentsContext{Boundary: boundary},
		)
	}
	if match("src/../outside/x.ts", "src/**") {
		t.Error("traversal escape must not match")
	}
	if match("src/link/evil.ts", "src/**") {
		t.Error("symlink escape must not match")
	}
	if match("src/dangling.txt", "src/**") {
		t.Error("dangling symlink escape must not match")
	}
	if !match("src/a.ts", "src/**") {
		t.Error("inside path should match")
	}
	if !match("src/sub/../a.ts", "src/**") {
		t.Error("normalized inside path should match")
	}
	if !match(filepath.Join(root, "src/a.ts"), "src/**") {
		t.Error("absolute inside path should match")
	}
	if !match("src/./a.ts", "src/a.ts") {
		t.Error("dot segment should normalize")
	}
}

func TestExplicitOutsidePatternsMatchWhatTheyName(t *testing.T) {
	_, outside, boundary := pathTestFixture(t)
	if !MatchesArguments(
		map[string]any{"filepath": filepath.Join(outside, "x.ts")},
		map[string]any{"filepath": filepath.ToSlash(outside) + "/**"},
		PermissionAllow,
		MatchesArgumentsContext{Boundary: boundary},
	) {
		t.Error("explicit outside pattern should match its outside location")
	}
	if !MatchesArguments(
		map[string]any{"filepath": "../shared/x.ts"},
		map[string]any{"filepath": "../shared/**"},
		PermissionAllow,
		MatchesArgumentsContext{Boundary: boundary},
	) {
		t.Error("explicit escaping pattern should match")
	}
	if !MatchesArguments(
		map[string]any{"filepath": "src/../outside/x.ts"},
		map[string]any{"filepath": "outside/**"},
		PermissionExclude,
		MatchesArgumentsContext{Boundary: boundary},
	) {
		t.Error("normalized outside path should match outside/**")
	}
}

func TestApplyPatchRulesMatchEveryOrAnyNamedFile(t *testing.T) {
	_, _, boundary := pathTestFixture(t)
	patch := func(files ...string) string {
		lines := []string{"*** Begin Patch"}
		for _, file := range files {
			lines = append(lines, "*** Update File: "+file, "@@", "-x", "+y")
		}
		lines = append(lines, "*** End Patch")
		return joinLines(lines)
	}
	check := func(files []string, rules []ToolPermissionPolicy) PermissionPolicy {
		return CheckToolPermission(
			ToolCallRequest{Name: "ApplyPatch", Arguments: map[string]any{"patch": patch(files...)}},
			ToolPermissions{Policies: rules},
			PermissionCheckContext{Boundary: boundary},
		).Permission
	}
	parsed, _ := ParseToolPattern("ApplyPatch(src/**)", PermissionAllow)
	if parsed.Tool != "ApplyPatch" || parsed.Permission != PermissionAllow || !reflect.DeepEqual(parsed.ArgumentMatches, map[string]any{"patch": "src/**"}) {
		t.Fatalf("unexpected parse: %+v", parsed)
	}
	if got := check([]string{"src/a.ts", "src/b.ts"}, RuleListsToPolicies(PermissionRuleLists{Allow: []string{"ApplyPatch(src/**)"}}, nil)); got != PermissionAllow {
		t.Fatalf("two src files expected allow, got %s", got)
	}
	if got := check([]string{"src/a.ts", "outside/b.ts"}, RuleListsToPolicies(PermissionRuleLists{Allow: []string{"ApplyPatch(src/**)"}}, nil)); got != PermissionAsk {
		t.Fatalf("mixed allowed files expected ask, got %s", got)
	}
	if got := check([]string{"src/../outside/b.ts"}, RuleListsToPolicies(PermissionRuleLists{Allow: []string{"ApplyPatch(src/**)"}}, nil)); got != PermissionAsk {
		t.Fatalf("traversal patch expected ask, got %s", got)
	}
	if got := check([]string{"src/a.ts", "outside/b.ts"}, RuleListsToPolicies(PermissionRuleLists{Deny: []string{"ApplyPatch(outside/**)"}}, nil)); got != PermissionExclude {
		t.Fatalf("deny patch expected exclude, got %s", got)
	}
	if got := CheckToolPermission(
		ToolCallRequest{Name: "ApplyPatch", Arguments: map[string]any{"patch": "not a patch"}},
		ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"ApplyPatch(src/**)"}}, nil)},
		PermissionCheckContext{Boundary: boundary},
	).Permission; got != PermissionExclude {
		t.Fatalf("unreadable patch expected exclude, got %s", got)
	}
}

func TestAlwaysGenerationScopesApplyPatch(t *testing.T) {
	patch := func(files ...string) string {
		lines := []string{"*** Begin Patch"}
		for _, file := range files {
			lines = append(lines, "*** Update File: "+file, "@@", "-x", "+y")
		}
		lines = append(lines, "*** End Patch")
		return joinLines(lines)
	}
	if got := requireRule(t, GeneratePolicyRule("ApplyPatch", map[string]any{"patch": patch("src/a.ts")})); got != "ApplyPatch(src/a.ts)" {
		t.Fatalf("single file patch rule: %q", got)
	}
	if got := requireRule(t, GeneratePolicyRule("ApplyPatch", map[string]any{"patch": patch("src/a.ts", "src/deep/b.ts")})); got != "ApplyPatch(src/**)" {
		t.Fatalf("multi-file patch rule: %q", got)
	}
	if rule := GeneratePolicyRule("ApplyPatch", map[string]any{"patch": "not a patch"}); rule != nil {
		t.Fatalf("unreadable patch should produce no rule, got %q", *rule)
	}
}

func TestEngineOwnsIssuedPolicyTables(t *testing.T) {
	rules := []string{}
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		RuleRepository: &testRuleRepo{
			load:     func() []ToolPermissionPolicy { return RuleListsToPolicies(PermissionRuleLists{Allow: rules}, nil) },
			appended: &rules,
		},
	})
	stale := engine.State().Permissions.Policies
	if !engine.OwnsPolicyTable(stale) {
		t.Fatal("stale snapshot should be owned")
	}
	if err := engine.PersistAllowRule("Bash", map[string]any{"command": "npm test"}); err != nil {
		t.Fatal(err)
	}
	current := engine.State().Permissions.Policies
	if reflect.ValueOf(current).Pointer() == reflect.ValueOf(stale).Pointer() {
		t.Fatal("policy table must be re-resolved after persist")
	}
	if !engine.OwnsPolicyTable(stale) {
		t.Fatal("stale snapshot must still be owned")
	}
	copied := append([]ToolPermissionPolicy{}, stale...)
	if engine.OwnsPolicyTable(copied) {
		t.Fatal("a copied table must not be owned")
	}
	if got := engine.Check(bash("npm test --watch")).Permission; got != PermissionAllow {
		t.Fatalf("persisted rule expected allow, got %s", got)
	}
	engine.Dispose()
}

func TestReviewFixesOverlayExclusiveAgentAndAlwaysScope(t *testing.T) {
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:            PermissionModeDefault,
		OverlayPolicies: []ToolPermissionPolicy{{Tool: "mcp__srv__tool", Permission: PermissionExclude}},
	})
	if got := engine.Check(ToolCallRequest{Name: "mcp__srv__tool", Arguments: map[string]any{}}).Permission; got != PermissionExclude {
		t.Fatalf("overlay exclude for unlisted tool expected exclude, got %s", got)
	}
	engine.Dispose()

	exclusive := NewPermissionEngine(PermissionEngineOptions{Mode: PermissionModePlan})
	exclusive.SetAgentPolicies([]ToolPermissionPolicy{
		{Tool: "Write", Permission: PermissionAllow},
		{Tool: "*", Permission: PermissionAllow},
	}, true)
	if got := exclusive.Check(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/a.ts", "content": "x"}}).Permission; got != PermissionExclude {
		t.Fatalf("exclusive agent policies must not widen plan, got %s", got)
	}
	exclusive.SwitchMode(PermissionModeDontAsk)
	if got := exclusive.Check(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "x"}}).Permission; got != PermissionAllow {
		t.Fatalf("dontAsk read expected allow, got %s", got)
	}
	exclusive.SetAgentPolicies([]ToolPermissionPolicy{{Tool: "Read", Permission: PermissionExclude}}, true)
	if got := exclusive.Check(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "x"}}).Permission; got != PermissionExclude {
		t.Fatalf("exclusive agent exclude expected exclude, got %s", got)
	}
	exclusive.Dispose()

	if rule := GeneratePolicyRule("Workflow", map[string]any{"script": "x"}); rule != nil {
		t.Fatal("Workflow should not get a bare rule")
	}
	if rule := GeneratePolicyRule("Computer", map[string]any{"action": "click"}); rule != nil {
		t.Fatal("Computer should not get a bare rule")
	}
	if rule := GeneratePolicyRule("SummonTeam", map[string]any{}); rule != nil {
		t.Fatal("SummonTeam should not get a bare rule")
	}
	if rule := GeneratePolicyRule("mcp__srv__tool", map[string]any{}); rule != nil {
		t.Fatal("mcp tool should not get a bare rule")
	}
	if rule := GeneratePolicyRule("Bash", map[string]any{}); rule != nil {
		t.Fatal("Bash without command should not get a rule")
	}

	rules := []string{}
	persistEngine := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		RuleRepository: &testRuleRepo{
			load:     func() []ToolPermissionPolicy { return nil },
			appended: &rules,
		},
	})
	_ = persistEngine.PersistAllowRule("Computer", map[string]any{"action": "click"})
	if len(rules) != 0 {
		t.Fatalf("no rule should be appended for unscoped tool, got %v", rules)
	}
	_ = persistEngine.PersistAllowRule("Bash", map[string]any{"command": "ls"})
	if !reflect.DeepEqual(rules, []string{"Bash(ls*)"}) {
		t.Fatalf("unexpected appended rules: %v", rules)
	}
	persistEngine.Dispose()
}

func TestAuthorizeFullAccessDoesNotBypassDestructiveBash(t *testing.T) {
	prompted := 0
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			prompted++
			return PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}
		},
	})
	engine.Approvals.GrantFullAccess("")
	result := engine.Authorize(bash("git reset --hard"), AuthorizeOptions{})
	if result.Approved || prompted != 1 {
		t.Fatalf("destructive command must prompt despite full access: approved=%v prompted=%d", result.Approved, prompted)
	}
	engine.Dispose()
}

func TestAuthorizeRechecksTableWhenPromptChangesMode(t *testing.T) {
	var engine *PermissionEngine
	engine = NewPermissionEngine(PermissionEngineOptions{
		Mode: PermissionModeDefault,
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			engine.SwitchMode(PermissionModePlan)
			return PermissionRequestResult{Approved: true, Decision: PermissionDecisionOnce}
		},
	})
	result := engine.Authorize(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/a.ts", "content": "x"}}, AuthorizeOptions{})
	if result.Approved {
		t.Fatal("write must be refused after prompt switched to plan mode")
	}
	if result.Check.Permission != PermissionExclude {
		t.Fatalf("expected exclude check, got %s", result.Check.Permission)
	}
	engine.Dispose()
}

func TestPermissionWriteLockReleaseDoesNotRemoveSuccessorLock(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "settings.json.lock")
	_, err := WithPermissionWriteLock(lockPath, func() (struct{}, error) {
		return struct{}{}, os.WriteFile(lockPath, []byte("successor-token"), 0o644)
	}, &PermissionWriteLockOptions{WaitMs: 100})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "successor-token" {
		t.Fatalf("successor lock was removed or overwritten: %q", string(data))
	}
}

func TestExplicitEmptyPermissionsSectionSkipsLegacyYAML(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "permissions.yaml"), []byte("allow:\n  - Bash(ls*)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": []string{}}})
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	service := settings.NewSettingsService(settings.SettingsServiceOptions{HomeDir: dir, GlobalDir: dir, Cwd: dir})
	repo := NewSettingsRuleRepository(SettingsRuleRepositoryOptions{Service: service, GlobalDir: dir})
	policies := repo.LoadPolicies()
	if policies == nil || len(policies) != 0 {
		t.Fatalf("explicit empty permissions must return empty table, got %#v", policies)
	}
}

func TestAutoModeOutsideWorkspaceReadsAskHuman(t *testing.T) {
	boundaryRoot := filepath.Join(t.TempDir(), "tnt-auto-workspace")
	if err := os.MkdirAll(boundaryRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	prompted := 0
	classified := 0
	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:     PermissionModeAuto,
		Boundary: NewWorkspaceBoundary(boundaryRoot),
		Classifier: func(input AutoClassifierPromptInput, signal context.Context) AutoClassifierVerdict {
			classified++
			return AutoClassifierVerdict{Outcome: "allow", Reason: "looks safe"}
		},
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			prompted++
			return PermissionRequestResult{Approved: false, Decision: PermissionDecisionDeny}
		},
	})
	outside := engine.Authorize(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": filepath.Join(outsideDir, "hosts")}}, AuthorizeOptions{})
	if outside.Approved || prompted != 1 || classified != 0 {
		t.Fatalf("outside read must ask human without classification: approved=%v prompted=%d classified=%d", outside.Approved, prompted, classified)
	}
	inside := engine.Authorize(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": filepath.Join(boundaryRoot, "src", "app.ts")}}, AuthorizeOptions{})
	if !inside.Approved || prompted != 1 {
		t.Fatalf("inside read must be allowed: approved=%v prompted=%d", inside.Approved, prompted)
	}
	// 避免未使用的 time 导入告警：超时常量保持与 TS 一致。
	if DefaultPermissionTimeoutMs != 5*time.Minute.Milliseconds() {
		t.Fatal("unexpected permission timeout")
	}
}
