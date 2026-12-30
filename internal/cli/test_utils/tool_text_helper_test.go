// 只跑文本工具并在它返回媒体时失败，这样把结果当字符串读的测试才真的验证了契约。
//
// Runs a text-only tool and fails if it ever answers with media, so a test
// that reads the answer as a string proves the contract it relies on.
//
// 来源：extensions/cli/test-utils/toolText.ts
package test_utils

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// TextRun 包装一个工具，把结果断言为文本。
func TextRun(tool *tools.Tool) func(args map[string]any) (string, error) {
	return func(args map[string]any) (string, error) {
		result, err := tool.Run(args, &tools.ToolRunContext{Signal: context.Background()})
		if err != nil {
			return "", err
		}
		text, ok := result.(string)
		if !ok {
			return "", fmt.Errorf("%s returned an object result, not text.", tool.Name)
		}
		return text, nil
	}
}
