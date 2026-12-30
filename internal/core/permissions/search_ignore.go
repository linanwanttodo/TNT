// 把权限策略里的文件 glob 转成搜索忽略模式，避免搜索/列目录泄漏被拒绝的文件。
//
// 来源：core/permissions/searchIgnore.ts
package permissions

import "strings"

// searchPathArgumentKeys 是文件作用域策略命名路径的参数键。
var searchPathArgumentKeys = []string{"file_path", "filepath", "path"}

// searchFileScopedTools 是规则谈论文件而非命令的工具集合。
var searchFileScopedTools = map[string]struct{}{
	"Read":       {},
	"Write":      {},
	"Edit":       {},
	"MultiEdit":  {},
	"ApplyPatch": {},
}

// PolicySearchIgnorePatterns 返回权限策略拒绝的路径 glob，形式为 ripgrep 忽略 glob。
func PolicySearchIgnorePatterns(permissions ToolPermissions) []string {
	seen := make(map[string]struct{})
	patterns := make([]string, 0)
	add := func(glob string) {
		if _, ok := seen[glob]; !ok {
			seen[glob] = struct{}{}
			patterns = append(patterns, glob)
		}
	}

	for _, policy := range permissions.Policies {
		if policy.Permission != PermissionExclude {
			continue
		}
		if policy.Subject == "path" {
			glob := strings.TrimPrefix(policy.SubjectPattern, "./")
			if strings.TrimSpace(glob) != "" {
				add(glob)
			}
			continue
		}
		if policy.Subject != "" {
			continue
		}
		if _, ok := searchFileScopedTools[policy.Tool]; !ok {
			continue
		}
		matches := policy.ArgumentMatches
		if matches == nil {
			continue
		}
		for _, key := range searchPathArgumentKeys {
			value, ok := matches[key].(string)
			if !ok {
				continue
			}
			glob := strings.TrimPrefix(value, "./")
			if strings.TrimSpace(glob) != "" {
				add(glob)
			}
		}
	}
	return patterns
}
