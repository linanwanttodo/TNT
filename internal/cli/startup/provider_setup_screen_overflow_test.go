package startup

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestProviderSetupScreenFitsSmallHeight(t *testing.T) {
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	defer i18n.SetLocale(previousLocale)

	screen := NewProviderSetupScreen(ProviderSetupScreenOptions{Embedded: true})
	screen.width = 80
	screen.height = 12
	screen.step = StepModel
	screen.baseURL = "https://api.deepseek.com/anthropic/v1"
	screen.apiKey = "test-key"
	screen.availableModels = make([]string, 12)
	for i := range screen.availableModels {
		screen.availableModels[i] = fmt.Sprintf("deepseek-model-%02d", i+1)
	}
	screen.modelIndex = 10

	frame := screen.View().Content
	if lines := strings.Split(frame, "\n"); len(lines) > screen.height {
		t.Fatalf("frame has %d lines, want <= %d:\n%s", len(lines), screen.height, frame)
	}
	if !strings.Contains(frame, "❯ deepseek-model-11") {
		t.Fatalf("selected model is clipped out:\n%s", frame)
	}
}
