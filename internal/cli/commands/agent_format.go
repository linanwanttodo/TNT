// --format agent 的输出整理：去掉 ANSI 控制序列、保留全部字段与内容，
// 合法 JSON 压成单行，给机器消费时既紧凑又不丢信息。
package commands

import (
	"encoding/json"
	"regexp"
	"strings"
)

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// formatAgentResponse 生成 agent 模式的最终答案文本。
func formatAgentResponse(response string) string {
	cleaned := ansiEscapePattern.ReplaceAllString(response, "")
	trimmed := strings.TrimSpace(cleaned)
	if trimmed != "" {
		var value any
		if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
			if encoded, err := json.Marshal(value); err == nil {
				return string(encoded)
			}
		}
	}
	return strings.TrimRight(cleaned, "\n")
}
