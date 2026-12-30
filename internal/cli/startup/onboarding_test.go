// 首次配置流程的测试：--config 错误透传、TNT_USE_BEDROCK、已有安装缺模型时重新运行向导。
//
// 来源：extensions/cli/src/startup/onboarding.test.ts
package startup

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func forceEnglishLocale(t *testing.T) {
	t.Helper()
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
}

func capturingStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()
	fn()
	_ = w.Close()
	data, _ := io.ReadAll(r)
	_ = r.Close()
	return string(data)
}

func TestOnboardingConfigFlagHandling(t *testing.T) {
	forceEnglishLocale(t)
	t.Run("should fail loudly when --config points to non-existent file", func(t *testing.T) {
		tempDir := t.TempDir()
		configPath := filepath.Join(tempDir, "non-existent.yaml")

		err := InitializeWithOnboarding(&configPath)
		if err == nil {
			t.Fatal("expected an error for a missing config file")
		}
		pattern := regexp.MustCompile(`Failed to load config from ".*non-existent\.yaml": .*(ENOENT|no such file)`)
		if !pattern.MatchString(err.Error()) {
			t.Fatalf("error %q does not match expected message", err.Error())
		}
	})

	t.Run("should fail loudly when --config points to malformed YAML file", func(t *testing.T) {
		tempDir := t.TempDir()
		configPath := filepath.Join(tempDir, "malformed.yaml")
		content := `
name: "Test Config"
models:
  - name: "GPT-4"
    provider: "openai"
    invalid_yaml_syntax: [unclosed array
`
		if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		err := InitializeWithOnboarding(&configPath)
		if err == nil {
			t.Fatal("expected an error for malformed YAML")
		}
		pattern := regexp.MustCompile(`Failed to load config from ".*malformed\.yaml": .+`)
		if !pattern.MatchString(err.Error()) {
			t.Fatalf("error %q does not match expected message", err.Error())
		}
	})

	t.Run("should fail loudly when --config points to file with missing required fields", func(t *testing.T) {
		tempDir := t.TempDir()
		configPath := filepath.Join(tempDir, "incomplete.yaml")
		content := `
name: "Incomplete Config"
models: "not a list"
`
		if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		err := InitializeWithOnboarding(&configPath)
		if err == nil {
			t.Fatal("expected an error for invalid schema")
		}
		pattern := regexp.MustCompile(`^Failed to load config from ".*": .+`)
		if !pattern.MatchString(err.Error()) {
			t.Fatalf("error %q does not match expected message", err.Error())
		}
	})

	t.Run("should handle different config path formats with proper error messages", func(t *testing.T) {
		testPaths := []string{
			"./non-existent.yaml",
			"/absolute/path/config.yaml",
			"../relative/config.yaml",
			"simple-name.yaml",
		}
		pattern := regexp.MustCompile(`Failed to load config from ".*": .+`)
		for _, configPath := range testPaths {
			path := configPath
			err := InitializeWithOnboarding(&path)
			if err == nil {
				t.Fatalf("expected an error for %q", configPath)
			}
			if !pattern.MatchString(err.Error()) {
				t.Fatalf("error %q for %q does not match expected message", err.Error(), configPath)
			}
		}
	})

	t.Run("should handle empty string config path", func(t *testing.T) {
		empty := ""
		if err := InitializeWithOnboarding(&empty); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("should not fall back to default config when explicit config fails", func(t *testing.T) {
		tempDir := t.TempDir()
		configPath := filepath.Join(tempDir, "bad-config.yaml")
		if err := os.WriteFile(configPath, []byte("invalid: yaml: content: ["), 0o644); err != nil {
			t.Fatal(err)
		}

		err := InitializeWithOnboarding(&configPath)
		if err == nil {
			t.Fatal("expected an error")
		}
		message := err.Error()
		if !regexp.MustCompile(`^Failed to load config from ".*": .+`).MatchString(message) {
			t.Fatalf("message %q missing prefix", message)
		}
		if !strings.Contains(message, configPath) {
			t.Fatalf("message %q missing config path", message)
		}
		for _, forbidden := range []string{"~/.tnt/config.yaml", "default config", "fallback"} {
			if strings.Contains(message, forbidden) {
				t.Fatalf("message %q unexpectedly mentions %q", message, forbidden)
			}
		}
	})

	t.Run("demonstrates the fix: explicit config failure vs no config provided", func(t *testing.T) {
		tempDir := t.TempDir()
		badConfigPath := filepath.Join(tempDir, "bad.yaml")
		if err := os.WriteFile(badConfigPath, []byte("invalid yaml ["), 0o644); err != nil {
			t.Fatal(err)
		}

		err := InitializeWithOnboarding(&badConfigPath)
		if err == nil || !strings.HasPrefix(err.Error(), `Failed to load config from "`) {
			t.Fatalf("explicit config error %v missing expected prefix", err)
		}

		// 未显式指定配置时不走同一条错误前缀；Go 版需要非交互测试环境以免进入向导。
		t.Setenv("NODE_ENV", "test")
		t.Setenv("TNT_USE_BEDROCK", "0")
		if err := InitializeWithOnboarding(nil); err != nil {
			if strings.HasPrefix(err.Error(), `Failed to load config from "`) {
				t.Fatalf("implicit config error %q must not use the explicit config prefix", err.Error())
			}
		}
	})
}

func TestBedrockEnvironmentVariable(t *testing.T) {
	forceEnglishLocale(t)
	t.Run("should bypass interactive options when TNT_USE_BEDROCK=1", func(t *testing.T) {
		t.Setenv("TNT_USE_BEDROCK", "1")
		var result bool
		output := capturingStdout(t, func() {
			result = RunOnboardingFlow(nil)
		})
		if !result {
			t.Fatal("expected onboarding to report success")
		}
		if !strings.Contains(output, "Using AWS Bedrock (TNT_USE_BEDROCK detected)") {
			t.Fatalf("output %q missing bedrock message", output)
		}
	})

	t.Run("should not bypass when TNT_USE_BEDROCK is not '1'", func(t *testing.T) {
		t.Setenv("TNT_USE_BEDROCK", "0")
		t.Setenv("NODE_ENV", "test")
		output := capturingStdout(t, func() {
			RunOnboardingFlow(nil)
		})
		if strings.Contains(output, "Using AWS Bedrock (TNT_USE_BEDROCK detected)") {
			t.Fatalf("output %q unexpectedly has bedrock message", output)
		}
	})
}

func TestInteractiveProviderOnboarding(t *testing.T) {
	t.Skip("需要向 cliconfig.RunProviderSetup 注入提问函数（待 03.4 暴露测试钩子后补上真实配置文件用例）")
}

func TestOnboardingWhenExistingInstallHasNoModel(t *testing.T) {
	forceEnglishLocale(t)
	setupHome := func(t *testing.T) string {
		t.Helper()
		home := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", home)
		t.Setenv("TNT_USE_BEDROCK", "1")
		return home
	}

	wroteBedrockMessage := func(t *testing.T, fn func()) bool {
		t.Helper()
		output := capturingStdout(t, fn)
		return strings.Contains(output, "TNT_USE_BEDROCK")
	}

	t.Run("runs the setup again when the config declares no model", func(t *testing.T) {
		home := setupHome(t)
		if err := os.WriteFile(filepath.Join(home, ".onboarding_complete"), []byte("2026-01-01T00:00:00.000Z"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("name: TNT\n# provider: openai\nmodels: []\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		wrote := wroteBedrockMessage(t, func() {
			if err := InitializeWithOnboarding(nil); err != nil {
				t.Errorf("InitializeWithOnboarding returned %v", err)
			}
		})
		if !wrote {
			t.Fatal("expected onboarding to run again")
		}
	})

	t.Run("leaves an install whose only model lives in settings alone", func(t *testing.T) {
		home := setupHome(t)
		if err := os.WriteFile(filepath.Join(home, ".onboarding_complete"), []byte("2026-01-01T00:00:00.000Z"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("name: TNT\n# provider: openai\nmodels: []\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		settings := `{"models":[{"name":"gpt-4o","provider":"openai","model":"gpt-4o"}]}`
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}

		wrote := wroteBedrockMessage(t, func() {
			if err := InitializeWithOnboarding(nil); err != nil {
				t.Errorf("InitializeWithOnboarding returned %v", err)
			}
		})
		if wrote {
			t.Fatal("settings model should count as a usable chat model")
		}
	})

	t.Run("still runs the setup when a settings model lacks its model id", func(t *testing.T) {
		home := setupHome(t)
		if err := os.WriteFile(filepath.Join(home, ".onboarding_complete"), []byte("2026-01-01T00:00:00.000Z"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("name: TNT\n# provider: openai\nmodels: []\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"models":[{"name":"gpt-4o","provider":"openai"}]}`), 0o644); err != nil {
			t.Fatal(err)
		}

		wrote := wroteBedrockMessage(t, func() {
			if err := InitializeWithOnboarding(nil); err != nil {
				t.Errorf("InitializeWithOnboarding returned %v", err)
			}
		})
		if !wrote {
			t.Fatal("expected onboarding to run when the settings model lacks its id")
		}
	})

	t.Run("leaves a config with a model alone", func(t *testing.T) {
		home := setupHome(t)
		if err := os.WriteFile(filepath.Join(home, ".onboarding_complete"), []byte("2026-01-01T00:00:00.000Z"), 0o644); err != nil {
			t.Fatal(err)
		}
		configYAML := "name: TNT\nmodels:\n  - name: gpt-4o\n    provider: openai\n"
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(configYAML), 0o644); err != nil {
			t.Fatal(err)
		}

		wrote := wroteBedrockMessage(t, func() {
			if err := InitializeWithOnboarding(nil); err != nil {
				t.Errorf("InitializeWithOnboarding returned %v", err)
			}
		})
		if wrote {
			t.Fatal("a config with a model should skip onboarding")
		}
	})
}
