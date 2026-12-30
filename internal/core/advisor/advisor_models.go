// 文件用途：advisor 角色模型的选择与同模型判定（对应 TS 的 advisorModels）。
// 来源：core/advisor/advisorModels.ts
package advisor

import "github.com/linanwanttodo/TNT/internal/core/config"

// AdvisorModelRole 是声明“负责复审工作”的模型角色。
const AdvisorModelRole = "advisor"

// FindAdvisorModel 返回第一个声明了 advisor 角色的已配置模型。
func FindAdvisorModel(models []*config.ModelConfig, role string) *config.ModelConfig {
	if role == "" {
		role = AdvisorModelRole
	}
	for _, model := range models {
		if model == nil {
			continue
		}
		for _, r := range model.Roles {
			if r == role {
				return model
			}
		}
	}
	return nil
}

// IsSameModel 判断两个条目是否为同一个模型：优先比 operator 给的 Name，缺名时退回 Model id。
func IsSameModel(first, second *config.ModelConfig) bool {
	if first == nil || second == nil {
		return false
	}
	id := func(m *config.ModelConfig) string {
		if m.Name != "" {
			return m.Name
		}
		return m.Model
	}
	return id(first) == id(second)
}
