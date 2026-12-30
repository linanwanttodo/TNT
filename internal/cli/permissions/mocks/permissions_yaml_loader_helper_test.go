// permissionsYamlLoader 的测试替身：与 TS 的 vi.fn mock 对齐，默认返回空配置。
//
// 来源：extensions/cli/src/permissions/__mocks__/permissionsYamlLoader.ts
package mocks

import (
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PermissionsYamlPath 返回默认的 permissions.yaml 路径。
func PermissionsYamlPath() string {
	return filepath.Join(util.Env.ContinueHome(), "permissions.yaml")
}

// LoadPermissionsYaml 默认不加载任何配置。
func LoadPermissionsYaml() any { return nil }

// ParseToolPattern 默认原样返回模式。
func ParseToolPattern(pattern string) string { return pattern }

// YamlConfigToPolicies 默认没有策略。
func YamlConfigToPolicies() []any { return nil }

// EnsurePermissionsYamlExists 默认什么都不做。
func EnsurePermissionsYamlExists() error { return nil }
