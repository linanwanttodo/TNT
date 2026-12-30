// Hook facet 表测试：每个事件至少一个 facet，guard 挂在可阻断工具的事件上，prompt 走 prompt facet。
//
// 来源：extensions/cli/src/hooks/facets.test.ts
package hooks

import (
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

func containsFacet(facets []HookFacet, want HookFacet) bool {
	for _, facet := range facets {
		if facet == want {
			return true
		}
	}
	return false
}

func TestHookFacetsNameAtLeastOneFacetForEveryEvent(t *testing.T) {
	for _, event := range corehooks.HookEventNames {
		if len(HookEventFacets[event]) == 0 {
			t.Errorf("event %s has no facets", event)
		}
	}
}

func TestHookFacetsKeepsGuardOnBlockingEvents(t *testing.T) {
	if !containsFacet(FacetsForHookEvent("PreToolUse"), HookFacetGuard) {
		t.Error("PreToolUse should contain guard")
	}
	if !containsFacet(FacetsForHookEvent("PermissionRequest"), HookFacetGuard) {
		t.Error("PermissionRequest should contain guard")
	}
}

func TestHookFacetsRoutesPromptContextThroughPromptFacet(t *testing.T) {
	if !containsFacet(FacetsForHookEvent("UserPromptSubmit"), HookFacetPrompt) {
		t.Error("UserPromptSubmit should contain prompt")
	}
	if !containsFacet(FacetsForHookEvent("SessionStart"), HookFacetPrompt) {
		t.Error("SessionStart should contain prompt")
	}
}
