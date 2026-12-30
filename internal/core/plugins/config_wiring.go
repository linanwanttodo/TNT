// 把宿主插件贡献接入 config 包的传统 JSON 配置加载路径。
package plugins

import (
	"github.com/linanwanttodo/TNT/internal/core/config"
)

func init() {
	config.SetPluginContributionsProvider(func() *config.PluginContributions {
		contributions := GetPluginContributions()
		if contributions == nil {
			return nil
		}
		out := &config.PluginContributions{MCPServers: contributions.MCPServers}
		for _, command := range contributions.Commands {
			out.Commands = append(out.Commands, config.PluginCommandContribution{
				Name:        command.Name,
				Description: command.Description,
				Content:     command.Content,
			})
		}
		for _, skill := range contributions.Skills {
			out.Skills = append(out.Skills, config.PluginSkillContribution{
				Name:             skill.Name,
				Description:      skill.Description,
				Path:             skill.Path,
				Group:            skill.Group,
				GroupDescription: skill.GroupDescription,
			})
		}
		return out
	})
}
