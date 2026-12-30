// 角色模型选择校正测试：summarize/chat/edit/apply 回退链、settings 覆盖与回写。
//
// 来源：core/config/selectedModels.vitest.ts
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const testProfile = "local"

var testRoles = []string{
	"chat", "edit", "apply", "summarize", "embed", "rerank", "autocomplete",
	"title", "classify", "subagent", "search", "advisor", "commitMessage",
}

func testModel(title string) *ModelInstance {
	return &ModelInstance{
		Title:               title,
		Model:               title,
		ProviderName:        "openai",
		ConfigurationStatus: "valid",
	}
}

func testConfig(byRole map[string][]*ModelInstance) *ModelSelectionConfig {
	modelsByRole := map[string][]*ModelInstance{}
	selected := map[string]*ModelInstance{}
	for _, role := range testRoles {
		modelsByRole[role] = byRole[role]
		selected[role] = nil
	}
	return &ModelSelectionConfig{ModelsByRole: modelsByRole, SelectedModelByRole: selected}
}

func setupGlobalContext(t *testing.T, selection map[string]*string) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if selection != nil {
		file := filepath.Join(util.GlobalDir(""), "index", "globalContext.json")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		payload := map[string]any{
			"selectedModelsByProfileId": map[string]any{
				testProfile: selection,
			},
		}
		encoded, _ := json.Marshal(payload)
		if err := os.WriteFile(file, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func rectify(t *testing.T, loaded *ModelSelectionConfig, selection map[string]*string, settingsDefaultModel string, settingsModelRoles map[string]string) *ModelSelectionConfig {
	t.Helper()
	setupGlobalContext(t, selection)
	return RectifySelectedModelsFromGlobalContext(loaded, testProfile, settingsDefaultModel, settingsModelRoles)
}

func chosen(result *ModelSelectionConfig, role string) string {
	if result.SelectedModelByRole[role] == nil {
		return ""
	}
	return result.SelectedModelByRole[role].Title
}

func lastWrittenProfile(t *testing.T) map[string]any {
	t.Helper()
	file := filepath.Join(util.GlobalDir(""), "index", "globalContext.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	selections, _ := parsed["selectedModelsByProfileId"].(map[string]any)
	profile, _ := selections[testProfile].(map[string]any)
	return profile
}

func TestSummarizeUsesFirstTaggedModel(t *testing.T) {
	strong, cheap := testModel("strong"), testModel("cheap")
	result := rectify(t, testConfig(map[string][]*ModelInstance{
		"chat":      {strong},
		"summarize": {cheap, strong},
	}), nil, "", nil)
	if chosen(result, "summarize") != "cheap" || chosen(result, "chat") != "strong" {
		t.Fatalf("unexpected selections: summarize=%q chat=%q", chosen(result, "summarize"), chosen(result, "chat"))
	}
}

func TestSummarizeEmptyWhenNoModelCarriesRole(t *testing.T) {
	strong := testModel("strong")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"chat": {strong}}), nil, "", nil)
	if chosen(result, "summarize") != "" || chosen(result, "chat") != "strong" {
		t.Fatalf("unexpected selections")
	}
}

func TestSummarizeHonorsSavedSelection(t *testing.T) {
	first, picked := testModel("first"), testModel("picked")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"summarize": {first, picked}}),
		map[string]*string{"summarize": strPtr("picked")}, "", nil)
	if chosen(result, "summarize") != "picked" {
		t.Fatalf("saved selection lost: %q", chosen(result, "summarize"))
	}
}

func TestSummarizeFallsBackAndWritesBack(t *testing.T) {
	first, second := testModel("first"), testModel("second")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"summarize": {first, second}}),
		map[string]*string{"summarize": strPtr("removed-model")}, "", nil)
	if chosen(result, "summarize") != "first" {
		t.Fatalf("expected fallback to first, got %q", chosen(result, "summarize"))
	}
	if got, _ := lastWrittenProfile(t)["summarize"].(string); got != "first" {
		t.Fatalf("expected written summarize=first, got %v", lastWrittenProfile(t)["summarize"])
	}
}

func TestSummarizeRecordsResolvedModel(t *testing.T) {
	cheap := testModel("cheap")
	rectify(t, testConfig(map[string][]*ModelInstance{"summarize": {cheap}}), nil, "", nil)
	if got, _ := lastWrittenProfile(t)["summarize"].(string); got != "cheap" {
		t.Fatalf("expected written summarize=cheap, got %v", lastWrittenProfile(t))
	}
}

func TestChatPrefersSettingsDefault(t *testing.T) {
	saved, fromSettings := testModel("saved"), testModel("from-settings")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"chat": {saved, fromSettings}}),
		map[string]*string{"chat": strPtr("saved")}, "from-settings", nil)
	if chosen(result, "chat") != "from-settings" {
		t.Fatalf("settings default should win, got %q", chosen(result, "chat"))
	}
}

func TestChatIgnoresUnknownSettingsDefault(t *testing.T) {
	saved, first := testModel("saved"), testModel("first")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"chat": {first, saved}}),
		map[string]*string{"chat": strPtr("saved")}, "gone-model", nil)
	if chosen(result, "chat") != "saved" {
		t.Fatalf("saved chat selection should win, got %q", chosen(result, "chat"))
	}
}

func TestChatUsesSavedBeforeFirst(t *testing.T) {
	first, saved := testModel("first"), testModel("saved")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"chat": {first, saved}}),
		map[string]*string{"chat": strPtr("saved")}, "", nil)
	if chosen(result, "chat") != "saved" {
		t.Fatalf("expected saved, got %q", chosen(result, "chat"))
	}
}

func TestChatUsesFirstWhenNothingSelected(t *testing.T) {
	first, second := testModel("first"), testModel("second")
	result := rectify(t, testConfig(map[string][]*ModelInstance{"chat": {first, second}}), nil, "", nil)
	if chosen(result, "chat") != "first" {
		t.Fatalf("expected first, got %q", chosen(result, "chat"))
	}
}

func TestEditAndApplyChain(t *testing.T) {
	first, picked := testModel("first"), testModel("picked")
	result := rectify(t, testConfig(map[string][]*ModelInstance{
		"edit":  {first, picked},
		"apply": {picked, first},
	}), map[string]*string{
		"edit":  strPtr("picked"),
		"apply": strPtr("first"),
	}, "", nil)
	if chosen(result, "edit") != "picked" || chosen(result, "apply") != "first" {
		t.Fatalf("edit=%q apply=%q", chosen(result, "edit"), chosen(result, "apply"))
	}
}

func TestSettingsModelRolesSelections(t *testing.T) {
	loaded := testConfig(map[string][]*ModelInstance{
		"chat":      {testModel("gpt-4.1")},
		"summarize": {testModel("gpt-4.1"), testModel("gpt-4.1-mini")},
	})
	result := rectify(t, loaded, nil, "", map[string]string{"summarize": "gpt-4.1-mini"})
	if chosen(result, "chat") != "gpt-4.1" || chosen(result, "summarize") != "gpt-4.1-mini" {
		t.Fatalf("chat=%q summarize=%q", chosen(result, "chat"), chosen(result, "summarize"))
	}
}

func strPtr(s string) *string { return &s }
