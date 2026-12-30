// “总是允许”策略规则的生成与持久化：生成在 core，写入走分层 settings.json 规则仓库。
// 来源：extensions/cli/src/permissions/policyWriter.ts
package permissions

import (
	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// newSettingsRuleRepository 构造共享规则仓库：从分层 settings.json 读取规则并写回用户层。
func newSettingsRuleRepository() *coreperm.SettingsRuleRepository {
	globalDir := util.Env.ContinueHome()
	return coreperm.NewSettingsRuleRepository(coreperm.SettingsRuleRepositoryOptions{
		Service:   settings.NewSettingsService(settings.SettingsServiceOptions{GlobalDir: globalDir}),
		GlobalDir: globalDir,
		Logger:    util.Logger,
	})
}

// GeneratePolicyRule 为一次已批准的调用生成规则字符串；nil 表示无法限定范围。
func GeneratePolicyRule(toolName string, toolArgs map[string]any) *string {
	return coreperm.GeneratePolicyRule(toolName, toolArgs)
}

// AddPolicyRule 把永久 allow 规则追加到 settings.json 的 permissions.allow。
// settings.json 是这里唯一写入的文件，permissions.yaml 只读。
func AddPolicyRule(policyRule string) error {
	return newSettingsRuleRepository().AppendAllowRule(policyRule)
}
