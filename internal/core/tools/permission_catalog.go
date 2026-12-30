// 权限检查的 CLI 绑定：把内置工具目录（readonly 标记与动态策略）与 ApplyPatch 路径提取
// 注册进 permissions 包，等价于 TS 的 toolPermissionChecker.ts 在模块加载时的注册。
//
// 来源：core/permissions/toolPermissionChecker.ts
package tools

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// RegisterBuiltInToolPermissionCatalog 注册内置工具目录与 ApplyPatch 路径提取器。
func RegisterBuiltInToolPermissionCatalog() {
	permissions.RegisterCliToolCatalog(
		func(toolName string) *permissions.PermissionToolInfo {
			for _, tool := range AllBuiltInTools() {
				if tool == nil || tool.Name != toolName {
					continue
				}
				info := &permissions.PermissionToolInfo{}
				if tool.Readonly {
					readonly := true
					info.Readonly = &readonly
				}
				if tool.EvaluateToolCallPolicy != nil {
					evaluate := tool.EvaluateToolCallPolicy
					info.EvaluateToolCallPolicy = func(basePolicy permissions.ToolPolicyVerdict, args map[string]any) permissions.ToolPolicyVerdict {
						raw := evaluate(string(basePolicy), args)
						if raw == nil {
							return basePolicy
						}
						switch verdict := permissions.ToolPolicyVerdict(fmt.Sprint(raw)); verdict {
						case permissions.ToolPolicyAllowedWithoutPermission, permissions.ToolPolicyAllowedWithPermission, permissions.ToolPolicyDisabled:
							return verdict
						default:
							return basePolicy
						}
					}
				}
				return info
			}
			return nil
		},
		func(patch string) []string {
			files, err := ParseApplyPatch(patch)
			if err != nil {
				return nil
			}
			paths := make([]string, 0, len(files))
			for _, file := range files {
				if file.Path != "" {
					paths = append(paths, file.Path)
				}
			}
			return paths
		},
	)
}

func init() {
	RegisterBuiltInToolPermissionCatalog()
}
