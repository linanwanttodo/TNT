// 文件用途：advisorSelection 的等价测试（模式校验、模型查找、选择回退）。
// 来源：core/advisor/advisorSelection.vitest.ts
package advisor

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

func selModel(name, model string, roles ...string) *config.ModelConfig {
	return &config.ModelConfig{Name: name, Provider: "openai", Model: model, Roles: roles}
}

func TestIsAdvisorMode(t *testing.T) {
	for _, mode := range []string{"session", "model", "agent"} {
		if !IsAdvisorMode(mode) {
			t.Errorf("%q should be a mode", mode)
		}
	}
	for _, mode := range []string{"role", ""} {
		if IsAdvisorMode(mode) {
			t.Errorf("%q should not be a mode", mode)
		}
	}
}

func TestFindConfiguredModel(t *testing.T) {
	session := selModel("session", "gpt-4o")
	reviewer := selModel("reviewer", "gpt-5", "advisor")
	named := selModel("gpt-4o", "internal-a")

	if got := FindConfiguredModel([]*config.ModelConfig{session, reviewer}, "reviewer"); got != reviewer {
		t.Fatalf("match by name failed: %+v", got)
	}
	if got := FindConfiguredModel([]*config.ModelConfig{session, reviewer}, "gpt-5"); got != reviewer {
		t.Fatalf("match by model id failed: %+v", got)
	}
	if got := FindConfiguredModel([]*config.ModelConfig{session, reviewer}, " REVIEWER "); got != reviewer {
		t.Fatalf("match case/space-insensitive failed: %+v", got)
	}
	if got := FindConfiguredModel([]*config.ModelConfig{session}, "missing"); got != nil {
		t.Fatalf("expected nil for unknown name: %+v", got)
	}
	if got := FindConfiguredModel([]*config.ModelConfig{session}, "   "); got != nil {
		t.Fatalf("expected nil for blank name: %+v", got)
	}
	if got := FindConfiguredModel(nil, "session"); got != nil {
		t.Fatalf("expected nil for nil models: %+v", got)
	}
	if got := FindConfiguredModel([]*config.ModelConfig{session, named}, "gpt-4o"); got != named {
		t.Fatalf("entry name should win over another entry's model id: %+v", got)
	}
}

func assertSelection(t *testing.T, sel *AdvisorSelection, wantModel *config.ModelConfig, source string, separate bool, fallback, requested string) {
	t.Helper()
	if sel == nil {
		t.Fatalf("expected a selection")
	}
	if sel.Model != wantModel || sel.Source != source || sel.Separate != separate || sel.Fallback != fallback || sel.Requested != requested {
		t.Fatalf("selection = %+v, want model=%v source=%q separate=%v fallback=%q requested=%q",
			sel, wantModel, source, separate, fallback, requested)
	}
}

func TestSelectAdvisorModel(t *testing.T) {
	session := selModel("session", "gpt-4o")
	reviewer := selModel("reviewer", "gpt-5", "advisor")
	other := selModel("other", "gpt-4o-mini")

	t.Run("keeps the role model when no mode is set", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}})
		assertSelection(t, sel, reviewer, "configured-role", true, "", "")
	})

	t.Run("self-reviews when no mode and no role model exist", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, other}})
		assertSelection(t, sel, session, "session", false, "", "")
	})

	t.Run("follows the session model in session mode", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}, Settings: &AdvisorSettings{Mode: "session"}})
		assertSelection(t, sel, session, "session", false, "", "")
	})

	t.Run("uses the named model in model mode", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer, other}, Settings: &AdvisorSettings{Mode: "model", Model: "other"}})
		assertSelection(t, sel, other, "explicit", true, "", "other")
	})

	t.Run("falls back when the named model is missing", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}, Settings: &AdvisorSettings{Mode: "model", Model: "gone"}})
		assertSelection(t, sel, session, "session", false, "model-missing", "gone")
	})

	t.Run("reports model-missing when model mode names nothing", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session}, Settings: &AdvisorSettings{Mode: "model"}})
		assertSelection(t, sel, session, "session", false, "model-missing", "")
	})

	t.Run("named session model is no second opinion", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session}, Settings: &AdvisorSettings{Mode: "model", Model: "session"}})
		assertSelection(t, sel, session, "explicit", false, "", "session")
	})

	t.Run("takes the model the agent names in agent mode", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}, Settings: &AdvisorSettings{Mode: "agent"}, AgentModel: "reviewer"})
		assertSelection(t, sel, reviewer, "agent-picked", true, "", "reviewer")
	})

	t.Run("falls back when the agent names an unknown model", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}, Settings: &AdvisorSettings{Mode: "agent"}, AgentModel: "ghost"})
		assertSelection(t, sel, session, "session", false, "agent-model-missing", "ghost")
	})

	t.Run("keeps the default choice when the agent names no model", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{SessionModel: session, ConfiguredModels: []*config.ModelConfig{session, reviewer}, Settings: &AdvisorSettings{Mode: "agent"}})
		assertSelection(t, sel, reviewer, "configured-role", true, "", "")
	})

	t.Run("answers nil when there is no model at all", func(t *testing.T) {
		if sel := SelectAdvisorModel(AdvisorSelectionInput{}); sel != nil {
			t.Fatalf("expected nil, got %+v", sel)
		}
		if sel := SelectAdvisorModel(AdvisorSelectionInput{ConfiguredModels: []*config.ModelConfig{other}, Settings: &AdvisorSettings{Mode: "session"}}); sel != nil {
			t.Fatalf("expected nil, got %+v", sel)
		}
	})

	t.Run("can review with a named model when the session has none", func(t *testing.T) {
		sel := SelectAdvisorModel(AdvisorSelectionInput{ConfiguredModels: []*config.ModelConfig{other}, Settings: &AdvisorSettings{Mode: "model", Model: "other"}})
		assertSelection(t, sel, other, "explicit", true, "", "other")
	})
}

func TestConfiguredReviewerNames(t *testing.T) {
	session := selModel("session", "gpt-4o")
	reviewer := selModel("reviewer", "gpt-5", "advisor")
	got := ConfiguredReviewerNames([]*config.ModelConfig{session, reviewer, selModel("", "gpt-4o-mini"), reviewer, nil})
	want := []string{"session", "reviewer", "gpt-4o-mini"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	if got := ConfiguredReviewerNames(nil); len(got) != 0 {
		t.Fatalf("expected empty for nil, got %v", got)
	}
	if got := ConfiguredReviewerNames([]*config.ModelConfig{nil}); len(got) != 0 {
		t.Fatalf("expected empty for [nil], got %v", got)
	}
}
