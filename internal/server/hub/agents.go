// 文件说明：从提供方注册表构建智能体与模型目录，并提供智能体/模型选择的校验与回退逻辑。
package hub

import (
	"github.com/linanwanttodo/TNT/internal/server/providers"
)

// AgentModel 描述某个智能体可选择的模型。
// 字段保持与客户端既有协议一致，供桌面端和移动端选择器直接使用。
type AgentModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Provider    string `json:"provider"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault,omitempty"`
}

// AgentInfo 描述一个智能体及其可选模型列表。
// Provider 字段表示模型厂商，与智能体标识相互独立。
type AgentInfo struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Provider    string       `json:"provider"`
	Models      []AgentModel `json:"models"`
}

// Agents 从提供方注册表构建智能体/模型目录副本。
// 每次返回新切片，调用方修改不会影响注册表内容。
func Agents() []AgentInfo {
	// 读取注册表并逐项转换为 AHP 目录结构。
	list := providers.List()
	out := make([]AgentInfo, 0, len(list))
	for _, p := range list {
		// 复制模型列表，保持对外结构稳定。
		models := make([]AgentModel, 0, len(p.Models))
		for _, m := range p.Models {
			models = append(models, AgentModel{
				ID:          m.ID,
				Name:        m.Name,
				Provider:    m.Vendor,
				Description: m.Description,
				IsDefault:   m.IsDefault,
			})
		}
		out = append(out, AgentInfo{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			Provider:    p.Vendor,
			Models:      models,
		})
	}
	return out
}

// ResolveAgentModel 校验智能体与模型选择，缺失或未知时回退到默认项。
// 先按智能体标识匹配，再按模型标识反查所属智能体，最后回退到首个智能体。
func ResolveAgentModel(agentID, modelID string) (string, string) {
	// 获取当前目录快照用于查找。
	catalog := Agents()
	var agent *AgentInfo
	for i := range catalog {
		if catalog[i].ID == agentID {
			agent = &catalog[i]
			break
		}
	}
	// 未提供有效智能体时，尝试根据模型标识反查所属智能体。
	if agent == nil && modelID != "" {
		for i := range catalog {
			for _, m := range catalog[i].Models {
				if m.ID == modelID {
					agent = &catalog[i]
					break
				}
			}
			if agent != nil {
				break
			}
		}
	}
	// 仍未匹配时使用默认智能体，保证会话总能得到有效标识。
	if agent == nil && len(catalog) > 0 {
		agent = &catalog[0]
	}
	if agent == nil {
		return "", ""
	}
	// 优先保留请求中的模型，其次选择默认模型，最后取首个模型。
	for _, m := range agent.Models {
		if m.ID == modelID {
			return agent.ID, m.ID
		}
	}
	for _, m := range agent.Models {
		if m.IsDefault {
			return agent.ID, m.ID
		}
	}
	if len(agent.Models) > 0 {
		return agent.ID, agent.Models[0].ID
	}
	return agent.ID, ""
}
