// 共享选项继承测试。
//
// 来源：extensions/cli/src/config/sharedOptions.test.ts
package config

import "testing"

func TestMergeParentOptions(t *testing.T) {
	t.Run("inherits the step cap for subcommands", func(t *testing.T) {
		parent := map[string]any{"maxSteps": 7}
		merged := MergeParentOptions(parent, map[string]any{})
		if merged["maxSteps"] != 7 {
			t.Fatalf("expected maxSteps 7, got %v", merged["maxSteps"])
		}
	})

	t.Run("does not overwrite subcommand values", func(t *testing.T) {
		parent := map[string]any{"maxSteps": 7, "config": "parent.yaml"}
		merged := MergeParentOptions(parent, map[string]any{"maxSteps": 3})
		if merged["maxSteps"] != 3 || merged["config"] != "parent.yaml" {
			t.Fatalf("unexpected merge: %+v", merged)
		}
	})
}

func TestAddCommonOptions(t *testing.T) {
	options := AddCommonOptions([]CommonOptionSpec{{Flag: "--custom", Description: "custom"}})
	if len(options) <= 1 || options[0].Flag != "--custom" {
		t.Fatalf("unexpected options: %+v", options)
	}
	found := false
	for _, option := range options {
		if option.Flag == "--config <path>" {
			found = true
		}
	}
	if !found {
		t.Fatal("common options should include --config")
	}
}
