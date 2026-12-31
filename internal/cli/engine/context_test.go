package engine

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestActiveModelIdentityFeedsEnvironmentSection(t *testing.T) {
	previous := services.Services.Model.GetState()
	services.Services.Model.SetCurrentState(coreservices.ModelServiceState{
		Model: &coreconfig.ModelConfig{Model: "deepseek-chat", Provider: "openai"},
	})
	t.Cleanup(func() { services.Services.Model.SetCurrentState(previous) })

	if got := coreagent.EnvironmentSection(); !strings.Contains(got, "Model: deepseek-chat (provider: openai)") {
		t.Fatalf("EnvironmentSection() missing model identity: %q", got)
	}
}

func TestCurrentPromptCacheKeyFollowsChatHistorySession(t *testing.T) {
	previous := services.Services.ChatHistory.GetState()
	state := previous
	state.SessionID = "engine-test-session"
	services.Services.ChatHistory.SetCurrentState(state)
	t.Cleanup(func() { services.Services.ChatHistory.SetCurrentState(previous) })

	key := cache.CurrentPromptCacheKey()
	if key == nil || *key != "tnt-engine-test-session" {
		t.Fatalf("CurrentPromptCacheKey() = %v, want tnt-engine-test-session", key)
	}
}
