// 扫描 managed / user / project 规则目录里的 markdown 规则文件，返回应始终
// 应用的规则及其元数据；同时提供 config.yaml 规则读取入口。
//
// 来源：core/agent/markdownRules.ts
package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// configYamlRulesProvider 对应 TS 中从 serviceContainer 取配置并读 rules。
// shortcut: core/services 服务容器尚未落盘（batch 16.2），先保留注入点；
// 未注入时没有 config-yaml 规则集（与嵌入式宿主无容器时一致，不是失败）。
var configYamlRulesProvider func() ([]string, error)

// SetConfigYamlRulesProvider 注入 config-yaml 规则读取器。
func SetConfigYamlRulesProvider(provider func() ([]string, error)) {
	configYamlRulesProvider = provider
}

// GetConfigYamlRules 返回 config.yaml 里的规则文本列表。
func GetConfigYamlRules() []string {
	if configYamlRulesProvider == nil {
		return []string{}
	}
	rules, err := configYamlRulesProvider()
	if err != nil {
		return []string{}
	}
	return rules
}

func getRuleNameFromPath(filePath string) string {
	segments := strings.FieldsFunc(filePath, func(r rune) bool { return r == '/' || r == '\\' })
	start := 0
	if len(segments) > 2 {
		start = len(segments) - 2
	}
	lastTwoParts := make([]string, 0, 2)
	for _, segment := range segments[start:] {
		if segment != "" {
			lastTwoParts = append(lastTwoParts, segment)
		}
	}
	return strings.TrimSuffix(strings.Join(lastTwoParts, "/"), ".md")
}

// ManagedRulesDir 返回整机部署的规则目录（个人文件之前生效）。
func ManagedRulesDir() string {
	if fromEnv := os.Getenv("TNT_MANAGED_RULES_DIR"); fromEnv != "" {
		return fromEnv
	}
	if runtime.GOOS == "windows" {
		programData := os.Getenv("PROGRAMDATA")
		if programData == "" {
			programData = `C:\ProgramData`
		}
		return filepath.Join(programData, "TNT", "rules")
	}
	return "/etc/tnt/rules"
}

func listMarkdownFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	found := []string{}
	for _, entry := range entries {
		fullPath := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			nested, err := listMarkdownFiles(fullPath)
			if err != nil {
				return nil, err
			}
			for _, n := range nested {
				found = append(found, filepath.Join(entry.Name(), n))
			}
		} else if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".md") {
			found = append(found, entry.Name())
		}
	}
	return found, nil
}

func frontmatterString(frontmatter markdown.RuleFrontmatter, key string) string {
	if value, ok := frontmatter[key].(string); ok {
		return value
	}
	return ""
}

func frontmatterBool(frontmatter markdown.RuleFrontmatter, key string) (bool, bool) {
	value, exists := frontmatter[key]
	if !exists {
		return false, false
	}
	flag, ok := value.(bool)
	return flag, ok
}

// LoadMarkdownRulesWithMetadata 扫描三层规则目录，返回总是应用的规则及元数据。
func LoadMarkdownRulesWithMetadata() []schemas.RuleObject {
	cwd := util.WorkspaceRoot(context.Background())
	// 从最不具体到最具体，与参考实现的分层一致：整机部署、用户个人、项目。
	rulesDirs := []string{
		ManagedRulesDir(),
		filepath.Join(util.Env.ContinueHome(), "rules"),
		filepath.Join(cwd, ".tnt", "rules"),
	}

	rules := []schemas.RuleObject{}
	for _, dir := range rulesDirs {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		files, err := listMarkdownFiles(dir)
		if err != nil {
			continue
		}
		// 读目录顺序不保证字母序，而规则会进入缓存前缀，先排序再读取。
		sort.Strings(files)
		for _, file := range files {
			if !strings.HasSuffix(file, ".md") {
				continue
			}
			filePath := filepath.Join(dir, file)
			stat, err := os.Stat(filePath)
			if err != nil || !stat.Mode().IsRegular() {
				continue
			}
			content := loadInstructionFile(filePath)
			frontmatter, markdownText := markdown.ParseMarkdownRule(content)

			if invokable, ok := frontmatterBool(frontmatter, "invokable"); ok && invokable {
				continue
			}

			alwaysApplyValue, hasAlwaysApply := frontmatterBool(frontmatter, "alwaysApply")
			isAlwaysApply := false
			if hasAlwaysApply {
				isAlwaysApply = alwaysApplyValue
			} else if _, hasGlobs := frontmatter["globs"]; !hasGlobs {
				if _, hasRegex := frontmatter["regex"]; !hasRegex {
					isAlwaysApply = true
				}
			}

			if isAlwaysApply && strings.TrimSpace(markdownText) != "" {
				ruleName := frontmatterString(frontmatter, "name")
				if ruleName == "" {
					ruleName = getRuleNameFromPath(file)
				}
				truely := true
				sourceFile := filePath
				rule := schemas.RuleObject{
					Name:        ruleName,
					Rule:        markdownText,
					Globs:       frontmatter["globs"],
					Regex:       frontmatter["regex"],
					AlwaysApply: &truely,
					SourceFile:  &sourceFile,
				}
				if description := frontmatterString(frontmatter, "description"); description != "" {
					rule.Description = &description
				}
				rules = append(rules, rule)
			}
		}
	}
	return rules
}

func loadInstructionFile(filePath string) string {
	return prompt.LoadInstructionFile(filePath)
}
