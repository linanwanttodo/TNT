// 计算自动补全的停止词。
// 来源：core/autocomplete/templating/getStopTokens.ts
package templating

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	doubleNewline        = "\n\n"
	windowsDoubleNewline = "\r\n\r\n"
	srcDirectory         = "/src/"
	pythonEncoding       = "#- coding: utf-8"
	codeBlockEnd         = "```"
)

// starcoder2 倾向输出以字母 t 开头的伪影。
var starCoder2TArtifacts = []string{"t.", "\nt", "<file_sep>"}

// commonStops 是所有模型通用的停止词（对应 TS 的 commonStops）。
var commonStops = []string{srcDirectory, pythonEncoding, codeBlockEnd}

// GetStopTokens 合并模板自带的 stop 与通用 stop，对 starcoder2 追加伪影停止词。
func GetStopTokens(completionOptions *core.BaseCompletionOptions, lang coreutil.LanguageInfo, model string) []string {
	_ = lang
	stopTokens := make([]string, 0, len(commonStops)+3)
	if completionOptions != nil {
		stopTokens = append(stopTokens, completionOptions.Stop...)
	}
	stopTokens = append(stopTokens, commonStops...)
	if strings.Contains(strings.ToLower(model), "starcoder2") {
		stopTokens = append(stopTokens, starCoder2TArtifacts...)
	}
	return stopTokens
}
