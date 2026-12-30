// addPolicyRule 只写 settings.json：追加、去重、并发安全且不丢其它设置。
// 来源：extensions/cli/src/permissions/policyWriter.append.test.ts
package permissions

import (
	"encoding/json"
	"os"
	"sort"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

// isolateSettingsEnv 把全局目录与 HOME 都隔离到临时目录，避免读到开发者本机设置。
func isolateSettingsEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

func allowRules(t *testing.T) []string {
	t.Helper()
	settings := config.LoadSettings("")
	permissions, _ := settings["permissions"].(map[string]any)
	if permissions == nil {
		return nil
	}
	return anyToStrings(permissions["allow"])
}

func anyToStrings(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func TestAddPolicyRuleAppendsToSettings(t *testing.T) {
	isolateSettingsEnv(t)
	if err := AddPolicyRule("Bash(ls*)"); err != nil {
		t.Fatalf("AddPolicyRule: %v", err)
	}
	got := allowRules(t)
	if len(got) != 1 || got[0] != "Bash(ls*)" {
		t.Fatalf("allow = %v, want [Bash(ls*)]", got)
	}
	data, err := os.ReadFile(config.SettingsPath(""))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var written map[string]any
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatalf("parse settings: %v", err)
	}
	permissions, _ := written["permissions"].(map[string]any)
	if got := anyToStrings(permissions["allow"]); len(got) != 1 || got[0] != "Bash(ls*)" {
		t.Fatalf("written allow = %v, want [Bash(ls*)]", got)
	}
}

func TestAddPolicyRuleDoesNotDuplicate(t *testing.T) {
	isolateSettingsEnv(t)
	if err := AddPolicyRule("Bash(ls*)"); err != nil {
		t.Fatal(err)
	}
	if err := AddPolicyRule("Bash(ls*)"); err != nil {
		t.Fatal(err)
	}
	if got := allowRules(t); len(got) != 1 || got[0] != "Bash(ls*)" {
		t.Fatalf("allow = %v, want single [Bash(ls*)]", got)
	}
}

func TestAddPolicyRuleKeepsEveryRuleUnderConcurrency(t *testing.T) {
	isolateSettingsEnv(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, rule := range []string{"Bash(ls*)", "Bash(pwd*)"} {
		wg.Add(1)
		go func(rule string) {
			defer wg.Done()
			errs <- AddPolicyRule(rule)
		}(rule)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("AddPolicyRule: %v", err)
		}
	}
	got := allowRules(t)
	sort.Strings(got)
	if len(got) != 2 || got[0] != "Bash(ls*)" || got[1] != "Bash(pwd*)" {
		t.Fatalf("allow = %v, want [Bash(ls*) Bash(pwd*)]", got)
	}
}

func TestAddPolicyRuleKeepsUntouchedSettings(t *testing.T) {
	isolateSettingsEnv(t)
	seed, err := json.Marshal(map[string]any{
		"permissions": map[string]any{"ask": []string{"Write"}},
		"env":         map[string]any{"TNT_LOG_LEVEL": "debug"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.SettingsPath(""), seed, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AddPolicyRule("Bash(ls*)"); err != nil {
		t.Fatalf("AddPolicyRule: %v", err)
	}
	settings := config.LoadSettings("")
	permissions, _ := settings["permissions"].(map[string]any)
	if got := anyToStrings(permissions["ask"]); len(got) != 1 || got[0] != "Write" {
		t.Errorf("ask = %v, want [Write]", got)
	}
	if got := anyToStrings(permissions["allow"]); len(got) != 1 || got[0] != "Bash(ls*)" {
		t.Errorf("allow = %v, want [Bash(ls*)]", got)
	}
	env, _ := settings["env"].(map[string]any)
	if env == nil || env["TNT_LOG_LEVEL"] != "debug" {
		t.Errorf("env = %#v, want TNT_LOG_LEVEL=debug", settings["env"])
	}
}
