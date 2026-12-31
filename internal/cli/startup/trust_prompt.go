// 首次应用项目级设置、hooks 与 MCP 服务器前的信任确认。
// 用户同意后记录当前内容的信任；拒绝则项目层继续被忽略。
//
// 来源：extensions/cli/src/startup/trustPrompt.ts
package startup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// TrustPromptOptions 是 MaybePromptForProjectTrust 的可选参数。
type TrustPromptOptions struct {
	Cwd string
	// Interactive 覆盖交互判定；不传按 defaultInteractive 决定。
	Interactive *bool
	// Ask 是提问函数，默认使用 core/utils 的 Question。
	Ask func(prompt string) (string, error)
}

func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// defaultInteractive 在测试/CI/管道环境默认不提问。
func defaultInteractive() bool {
	testEnv := os.Getenv("NODE_ENV") == "test" ||
		os.Getenv("CI") == "true" ||
		os.Getenv("VITEST") == "true" ||
		os.Getenv("GITHUB_ACTIONS") == "true" ||
		DetectAgentEnv().IsAgent
	return stdinIsTTY() && !testEnv
}

// MaybePromptForProjectTrust 在项目层首次生效前询问信任；非交互环境直接返回。
// 必须在 services 读取项目层之前调用，同意后的信任覆盖首次加载。
func MaybePromptForProjectTrust(options TrustPromptOptions) error {
	interactive := defaultInteractive()
	if options.Interactive != nil {
		interactive = *options.Interactive
	}
	if !interactive {
		return nil
	}

	cwd := options.Cwd
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}
	files := coreconfig.ProjectConfigFiles(cwd)
	if len(files) == 0 || coreconfig.IsProjectTrusted(cwd) {
		return nil
	}

	fmt.Println(blue(i18n.T("startup.trustTitle", nil)))
	for _, file := range files {
		rel, err := filepath.Rel(cwd, file)
		if err != nil {
			rel = file
		}
		fmt.Println("  " + rel)
	}

	ask := options.Ask
	if ask == nil {
		ask = coreutils.Question
	}
	answer, err := ask(i18n.T("startup.trustQuestion", nil))
	if err != nil {
		return err
	}
	normalized := strings.ToLower(strings.TrimSpace(answer))
	if normalized == "y" || normalized == "yes" {
		coreconfig.TrustProject(cwd)
		fmt.Println(green(i18n.T("startup.trustGranted", nil)))
	}
	return nil
}
