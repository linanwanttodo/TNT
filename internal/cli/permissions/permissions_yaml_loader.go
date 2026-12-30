// 旧的 permissions.yaml 读取与默认文件创建；规则解析复用 core。
// yaml 文件是只读遗留输入，settings.json 才是现在写规则的地方。
// 来源：extensions/cli/src/permissions/permissionsYamlLoader.ts
package permissions

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PermissionsYamlConfig 是 permissions.yaml 的三张规则清单。
type PermissionsYamlConfig struct {
	Allow   []string `yaml:"allow"`
	Ask     []string `yaml:"ask"`
	Exclude []string `yaml:"exclude"`
}

// defaultPermissionsYamlContent 与 TS 落盘的默认文件逐字节一致。
const defaultPermissionsYamlContent = `# tnt tool permissions

# Tools that are automatically allowed without prompting
allow: []

# Tools that require user confirmation before execution
ask: []

# Tools that are completely excluded (model won't know they exist)
exclude: []
`

// PermissionsYamlPath 返回 `$TNT_GLOBAL_DIR/permissions.yaml` 的绝对路径。
func PermissionsYamlPath() string {
	joined := filepath.Join(util.Env.ContinueHome(), "permissions.yaml")
	if abs, err := filepath.Abs(joined); err == nil {
		return abs
	}
	return joined
}

// LoadPermissionsYaml 读取并校验权限 YAML；文件缺失、结构非法或解析失败都返回 nil。
func LoadPermissionsYaml() *PermissionsYamlConfig {
	filePath := PermissionsYamlPath()
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		util.Logger.Error(err, map[string]any{"path": filePath})
		return nil
	}
	var raw any
	if err := yaml.Unmarshal(data, &raw); err == nil {
		if object, ok := raw.(map[string]any); ok {
			if cfg, valid := permissionsYamlFromObject(object); valid {
				return cfg
			}
		}
	}
	util.Logger.Warn("Invalid permissions YAML structure", map[string]any{"path": filePath})
	return nil
}

// permissionsYamlFromObject 只接受 allow/ask/exclude 三个键，且值必须为数组或空值。
func permissionsYamlFromObject(object map[string]any) (*PermissionsYamlConfig, bool) {
	cfg := &PermissionsYamlConfig{}
	for key, value := range object {
		if key != "allow" && key != "ask" && key != "exclude" {
			return nil, false
		}
		list, ok := yamlStringList(value)
		if !ok {
			return nil, false
		}
		switch key {
		case "allow":
			cfg.Allow = list
		case "ask":
			cfg.Ask = list
		case "exclude":
			cfg.Exclude = list
		}
	}
	return cfg, true
}

// yamlStringList 把 YAML 值转换为字符串列表；空值视为未设置，非数组视为非法。
func yamlStringList(value any) ([]string, bool) {
	if value == nil {
		return nil, true
	}
	if flag, ok := value.(bool); ok && !flag {
		return nil, true
	}
	if text, ok := value.(string); ok && text == "" {
		return nil, true
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
			continue
		}
		out = append(out, fmt.Sprint(item))
	}
	return out, true
}

// EnsurePermissionsYamlExists 确保目录与默认权限文件存在。
func EnsurePermissionsYamlExists() error {
	filePath := PermissionsYamlPath()
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(filePath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := util.WriteFileAtomically(filePath, defaultPermissionsYamlContent); err != nil {
		return err
	}
	util.Logger.Info("Created default permissions.yaml", map[string]any{"path": filePath})
	return nil
}

// ParseToolPattern 是 core 规则解析器的再导出。
func ParseToolPattern(pattern string, permission coreperm.PermissionPolicy) (coreperm.ToolPermissionPolicy, error) {
	return coreperm.ParseToolPattern(pattern, permission)
}

// YAMLConfigToPolicies 把 YAML 配置的三张清单转成策略（exclude → ask → allow 顺序）。
func YAMLConfigToPolicies(config PermissionsYamlConfig) []coreperm.ToolPermissionPolicy {
	return coreperm.RuleListsToPolicies(coreperm.PermissionRuleLists{
		Allow:   config.Allow,
		Ask:     config.Ask,
		Exclude: config.Exclude,
	}, nil)
}
