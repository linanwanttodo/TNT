// 最小 config.yaml：给不经配置加载就跑服务初始化的测试使用。
//
// A complete config.yaml for tests that initialize services without exercising
// config loading. The per-worker TNT_GLOBAL_DIR is isolated, so this writes
// into that worker's temp home and never the real one.
//
// 来源：extensions/cli/test-utils/minimalConfig.ts
package test_utils

import (
	"os"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MinimalConfig 是一份完整的最小配置内容。
const MinimalConfig = `name: Test
version: 1.0.0
schema: v1
models:
  - name: test-model
    provider: openai
    model: gpt-4
    apiKey: test-key
`

// WriteMinimalConfig 把最小配置写进全局目录下的 config.yaml。
func WriteMinimalConfig() error {
	home := util.Env.ContinueHome()
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "config.yaml"), []byte(MinimalConfig), 0o644)
}
