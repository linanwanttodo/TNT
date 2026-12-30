// 解析 --prompt 传入的多个 prompt 规格，并与初始 prompt 合并。
//
// 来源：extensions/cli/src/utils/promptProcessor.ts
package utils

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 依赖注入点，测试里替换。
var (
	processRuleFn = config.ProcessRule
	warnLog       = func(msg string) { util.Logger.Warn(msg) }
)

// ProcessAndCombinePrompts 逐个解析额外 prompt 后合并；返回 "" 表示没有任何 prompt（TS 的 undefined）。
// 单个规格解析失败只记 warning 并继续，和 TS 一致。
func ProcessAndCombinePrompts(additionalPrompts []string, initialPrompt string) string {
	if len(additionalPrompts) == 0 {
		return initialPrompt
	}

	processedPrompts := make([]string, 0, len(additionalPrompts))
	for _, spec := range additionalPrompts {
		processed, err := processRuleFn(spec)
		if err != nil {
			warnLog(fmt.Sprintf("Failed to process prompt %q: %s", spec, err))
			continue
		}
		processedPrompts = append(processedPrompts, processed)
	}

	if len(processedPrompts) == 0 {
		return initialPrompt
	}

	combinedPrompts := strings.Join(processedPrompts, "\n\n")
	if initialPrompt != "" {
		return combinedPrompts + "\n\n" + initialPrompt
	}
	return combinedPrompts
}

// PrependPrompt 把两段 prompt 用空行拼接并各自去首尾空白；都为空时返回 ""（TS 的 undefined）。
func PrependPrompt(prepend, original string) string {
	return strings.TrimSpace(strings.TrimSpace(prepend) + "\n\n" + strings.TrimSpace(original))
}
