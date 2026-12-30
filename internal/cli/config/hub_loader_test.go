// hubLoader 规则处理测试：直接内容原样返回，文件路径缺失时报错。
//
// 来源：extensions/cli/src/config/hubLoader.test.ts
package config

import (
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestProcessPromptOrRule(t *testing.T) {
	t.Run("direct content", func(t *testing.T) {
		for _, direct := range []string{
			"This is direct rule content",
			"tnt/sentry-nextjs",
			"# Rule\n\nThis is a multiline rule.",
		} {
			got, err := coreconfig.ProcessRule(direct)
			if err != nil || got != direct {
				t.Fatalf("want %q, got %q (%v)", direct, got, err)
			}
		}
	})

	t.Run("file paths", func(t *testing.T) {
		_, err := coreconfig.ProcessRule("./owner/package")
		if err == nil || !strings.Contains(err.Error(), `"./owner/package"`) || !strings.Contains(err.Error(), "Rule file not found") {
			t.Fatalf("unexpected error: %v", err)
		}
		_, err = coreconfig.ProcessRule("/nonexistent/rule.md")
		if err == nil || !strings.Contains(err.Error(), `"/nonexistent/rule.md"`) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
