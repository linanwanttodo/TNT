package commands

import (
	"errors"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

func TestDispatchPluginTUICommand(t *testing.T) {
	setupDispatchTest(t)
	sdk := plugins.NewTransformSDK(plugins.PluginRef{Name: "demo"})
	defer sdk.Dispose()
	sdk.TUICommand(plugins.TUICommand{
		Name:        "demo-ping",
		Description: "ping from plugin",
		Run: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "fail" {
				return "", errors.New("boom")
			}
			return "pong", nil
		},
	})

	result := HandleSlashCommands("/demo-ping", dispatchMockAssistant())
	if result == nil || result.Output != "pong" || !result.LocalOnly {
		t.Fatalf("unexpected result: %+v", result)
	}
	failed := HandleSlashCommands("/demo-ping fail", dispatchMockAssistant())
	if failed == nil || failed.Output != "boom" || !failed.LocalOnly {
		t.Fatalf("unexpected failure result: %+v", failed)
	}
}
