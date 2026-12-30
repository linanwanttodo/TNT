// `/info` 斜杠命令的输出：版本、配置、会话、用量与诊断信息。
// 用量块按会话实际记录的内容渲染：只报 token 不报价格的本地模型同样要显示用量。
//
// 来源：extensions/cli/src/startup/infoScreen.ts
package startup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// InfoTokensDetails 是用量的缓存 token 明细。
type InfoTokensDetails struct {
	CachedTokens     int
	CacheWriteTokens int
}

// InfoUsage 是会话累计用量。
type InfoUsage struct {
	TotalCost           float64
	PromptTokens        int
	CompletionTokens    int
	PromptTokensDetails *InfoTokensDetails
}

// InfoConfigInfo 是当前配置的展示信息。
type InfoConfigInfo struct {
	Name string
}

// InfoConfigState 是配置服务 getState() 的展示子集。
type InfoConfigState struct {
	Config     *InfoConfigInfo
	ConfigPath string
}

// InfoModelInfo 是当前模型名称。
type InfoModelInfo struct {
	Name string
}

// InfoSession 是当前会话的展示子集。
type InfoSession struct {
	Title     string
	SessionID string
}

// 会话/配置服务在 services 批次落盘前通过钩子注入，避免 startup 包直接依赖整套 services。
var (
	getConfigStateHook    = func() (InfoConfigState, bool) { return InfoConfigState{}, false }
	getModelInfoHook      = func() (InfoModelInfo, bool, error) { return InfoModelInfo{}, false, nil }
	getCurrentSessionHook = func() (InfoSession, error) {
		return InfoSession{}, errors.New("session not available")
	}
	getSessionFilePathHook = func() string { return "" }
	getSessionUsageHook    = func() (InfoUsage, error) {
		return InfoUsage{}, errors.New("session usage not available")
	}
)

// SetInfoHooks 供服务装配层注入会话与配置读取函数（对应 TS 里对 services / session 的直接引用）。
func SetInfoHooks(
	configState func() (InfoConfigState, bool),
	modelInfo func() (InfoModelInfo, bool, error),
	currentSession func() (InfoSession, error),
	sessionFilePath func() string,
	sessionUsage func() (InfoUsage, error),
) {
	if configState != nil {
		getConfigStateHook = configState
	}
	if modelInfo != nil {
		getModelInfoHook = modelInfo
	}
	if currentSession != nil {
		getCurrentSessionHook = currentSession
	}
	if sessionFilePath != nil {
		getSessionFilePathHook = sessionFilePath
	}
	if sessionUsage != nil {
		getSessionUsageHook = sessionUsage
	}
}

func getVersionInfo() []string {
	return []string{
		white("CLI Information:"),
		"  Version: " + green(currentVersion()),
		"  Working Directory: " + blue(mustGetwd()),
	}
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

func getConfigInfo() []string {
	lines := []string{"", white("Configuration:")}

	state, ok := getConfigStateHook()
	if !ok {
		lines = append(lines, "  "+red("Configuration service not available"))
		return lines
	}
	if state.Config != nil {
		lines = append(lines, "  "+gray("Using "+state.Config.Name))
	} else {
		lines = append(lines, "  "+red("Config not found"))
	}
	if state.ConfigPath != "" {
		lines = append(lines, "  Path: "+blue(state.ConfigPath))
	}

	// 当前模型信息：读取失败不影响其它配置行
	modelInfo, hasModel, err := getModelInfoHook()
	if err != nil {
		lines = append(lines, "  "+red("Error retrieving model info"))
	} else if hasModel && modelInfo.Name != "" {
		lines = append(lines, "  Model: "+cyan(modelInfo.Name))
	} else {
		lines = append(lines, "  Model: "+red("Not available"))
	}
	return lines
}

func getSessionInfo() []string {
	lines := []string{"", white("Session:")}

	session, err := getCurrentSessionHook()
	if err != nil {
		lines = append(lines, "  "+red("Session not available"))
		return lines
	}
	lines = append(lines,
		"  Title: "+green(session.Title),
		"  ID: "+gray(session.SessionID),
		"  File: "+blue(getSessionFilePathHook()),
	)
	return lines
}

func formatThousands(value int) string {
	raw := strconv.Itoa(value)
	negative := strings.HasPrefix(raw, "-")
	if negative {
		raw = raw[1:]
	}
	var b strings.Builder
	for i, ch := range raw {
		if i > 0 && (len(raw)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	if negative {
		return "-" + b.String()
	}
	return b.String()
}

// FormatUsageLines 渲染 `/info` 里由会话记录驱动的用量块。
// 只报 token 不报价格的提供商仍然显示输入/输出/总 token。
func FormatUsageLines(usage InfoUsage) []string {
	lines := []string{}
	hasTokens := usage.PromptTokens > 0 || usage.CompletionTokens > 0
	if usage.TotalCost <= 0 && !hasTokens {
		return []string{"  " + gray("No usage data yet")}
	}

	if usage.TotalCost > 0 {
		lines = append(lines, "  Total Cost: "+green(fmt.Sprintf("$%.6f", usage.TotalCost)))
	}
	lines = append(lines,
		"  Input Tokens: "+cyan(formatThousands(usage.PromptTokens)),
		"  Output Tokens: "+cyan(formatThousands(usage.CompletionTokens)),
	)

	if usage.PromptTokensDetails != nil && usage.PromptTokensDetails.CachedTokens > 0 {
		lines = append(lines, "  Cache Read Tokens: "+cyan(formatThousands(usage.PromptTokensDetails.CachedTokens)))
	}
	if usage.PromptTokensDetails != nil && usage.PromptTokensDetails.CacheWriteTokens > 0 {
		lines = append(lines, "  Cache Write Tokens: "+cyan(formatThousands(usage.PromptTokensDetails.CacheWriteTokens)))
	}

	totalTokens := usage.PromptTokens + usage.CompletionTokens
	lines = append(lines, "  Total Tokens: "+cyan(formatThousands(totalTokens)))
	return lines
}

func getUsageInfo() []string {
	lines := []string{"", white("Usage:")}

	usage, err := getSessionUsageHook()
	if err != nil {
		coreutil.Logger.Warn("Failed to get session usage:", err)
		lines = append(lines, "  "+red("Usage data not available"))
		return lines
	}
	lines = append(lines, FormatUsageLines(usage)...)
	return lines
}

func npmVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "npm", "--version")
	output, err := cmd.Output()
	if err != nil {
		coreutil.Logger.Warn("Failed to get npm version:", err)
		return "unknown"
	}
	return strings.TrimSpace(string(output))
}

func getDiagnosticInfo() []string {
	nodePath := ""
	if exe, err := os.Executable(); err == nil {
		nodePath = exe
	}
	invokedPath := ""
	if len(os.Args) > 1 {
		invokedPath = os.Args[1]
	}

	return []string{
		"",
		white("Diagnostic Info"),
		"  Currently running: tnt " + green(currentVersion()) + " (npm " + green(npmVersion()) + ")",
		"  Path: " + blue(nodePath),
		"  Invoked: " + blue(invokedPath),
	}
}

// InfoCommandResult 是 HandleInfoSlashCommand 的返回值（exit=false 表示不退出 TUI）。
type InfoCommandResult struct {
	Exit   bool
	Output string
}

// HandleInfoSlashCommand 汇总 `/info` 的全部区块。
func HandleInfoSlashCommand() InfoCommandResult {
	infoLines := []string{}
	infoLines = append(infoLines, getVersionInfo()...)
	infoLines = append(infoLines, getConfigInfo()...)
	infoLines = append(infoLines, getSessionInfo()...)
	infoLines = append(infoLines, getUsageInfo()...)
	infoLines = append(infoLines, getDiagnosticInfo()...)

	return InfoCommandResult{Exit: false, Output: strings.Join(infoLines, "\n")}
}
