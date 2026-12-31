// 首次运行的引导流程：检查 --config、TNT_USE_BEDROCK、测试/CI 环境，
// 交互终端走单屏向导写入 config.yaml，并维护 .onboarding_complete 标记。
//
// 来源：extensions/cli/src/startup/onboarding.ts
package startup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	cliconfig "github.com/linanwanttodo/TNT/internal/cli/config"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// CheckHasAcceptableModel 转发到 config 包的模型可用性检查（TS 的再导出）。
func CheckHasAcceptableModel(configPath string) bool {
	return cliconfig.CheckHasAcceptableModel(configPath)
}

// continueHome 返回全局状态目录。
func continueHome() string {
	return coreutil.GlobalDir("")
}

func stdoutIsTTY() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// runProviderSetupLine 是逐行提问路径，测试可替换。
var runProviderSetupLine = cliconfig.RunProviderSetup

// RunProviderSetupInk 在独立向导中收集提供商配置；返回 nil 表示用户取消。
func RunProviderSetupInk() *cliconfig.ProviderSetup {
	return RunProviderSetupScreen(ProviderSetupScreenOptions{
		OnComplete: func(cliconfig.ProviderSetup) error { return nil },
	})
}

// RunOnboardingFlow 决定是否运行首次配置向导；返回是否完成了配置写入。
func RunOnboardingFlow(configPath *string) bool {
	// 显式 --config 时不运行交互配置
	if configPath != nil {
		return false
	}

	// AWS Bedrock 环境变量优先于测试环境判断
	if os.Getenv("TNT_USE_BEDROCK") == "1" {
		fmt.Println(blue(i18n.T("setup.bedrock", nil)))
		return true
	}

	isTestEnv := os.Getenv("NODE_ENV") == "test" ||
		os.Getenv("CI") == "true" ||
		os.Getenv("VITEST") == "true" ||
		os.Getenv("GITHUB_ACTIONS") == "true" ||
		DetectAgentEnv().IsAgent ||
		!stdinIsTTY()
	if isTestEnv {
		if os.Getenv("ANTHROPIC_API_KEY") != "" {
			fmt.Println(blue(i18n.T("startup.anthropicKey", nil)))
			return false
		}
		return false
	}

	// 真实终端用单屏向导；无法渲染 Ink/Bubble Tea 的环境回退到逐行提问。
	var setup *cliconfig.ProviderSetup
	if stdoutIsTTY() {
		setup = RunProviderSetupInk()
	} else {
		s, err := runProviderSetupLine()
		if err != nil {
			return false
		}
		setup = &s
	}
	if setup == nil {
		return false
	}

	if err := cliconfig.WriteConfig(cliconfig.BuildConfigYAML(*setup)); err != nil {
		fmt.Fprintln(os.Stderr, red(i18n.T("setup.saveFailed", map[string]any{"reason": err.Error()})))
		return false
	}
	fmt.Println(green(i18n.T("setup.saved", map[string]any{"path": cliconfig.ConfigPath()})))
	return true
}

// IsFirstTime 报告首次运行标记是否缺失。
func IsFirstTime() bool {
	_, err := os.Stat(filepath.Join(continueHome(), ".onboarding_complete"))
	return os.IsNotExist(err)
}

// MarkOnboardingComplete 写入 ISO 时间戳完成标记（缺失目录会自动创建）。
func MarkOnboardingComplete() error {
	flagPath := filepath.Join(continueHome(), ".onboarding_complete")
	if err := os.MkdirAll(filepath.Dir(flagPath), 0o755); err != nil {
		return err
	}
	stamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	return os.WriteFile(flagPath, []byte(stamp), 0o644)
}

// InitializeWithOnboarding 加载显式配置，并在需要时补跑首次配置向导。
func InitializeWithOnboarding(configPath *string) error {
	firstTime := IsFirstTime()

	if configPath != nil {
		// --config 无效或格式错误时尽早抛出明确错误
		if _, err := coreconfig.LoadConfiguration(context.Background(), configPath, nil, nil, nil); err != nil {
			return fmt.Errorf("%s", i18n.T("startup.failedToLoadConfigFrom", map[string]any{
				"path":  *configPath,
				"error": fmt.Sprint(err),
			}))
		}
	}

	// 完成标记只说明向导跑过一次；升级后配置模型丢失或用户手动清空时，
	// 只要文件里仍没有可用的聊天模型就重新运行向导。
	if !firstTime {
		configFile := ""
		if configPath != nil {
			configFile = *configPath
		} else {
			configFile = coreconfig.DefaultConfigPath()
		}
		if cliconfig.CheckHasAcceptableModel(configFile) {
			return nil
		}
	}

	wasOnboarded := RunOnboardingFlow(configPath)
	if wasOnboarded {
		if err := MarkOnboardingComplete(); err != nil {
			return err
		}
	}
	return nil
}
