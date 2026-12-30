// ACP 鉴权方式：只向能运行终端的客户端提供终端配置入口。
// 来源：extensions/cli/src/acp/auth.ts
package acp

// TNTSetupAuthMethodID 是 TNT 配置鉴权方式 id。
const TNTSetupAuthMethodID = "tnt-setup"

// AuthCapability 是客户端鉴权能力。
type AuthCapability struct {
	Terminal bool `json:"terminal,omitempty"`
}

// ClientCapabilities 是 ACP 客户端能力（只保留用到的字段）。
type ClientCapabilities struct {
	Auth *AuthCapability `json:"auth,omitempty"`
}

// AuthMethod 是一种鉴权方式。
type AuthMethod struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Args        []string `json:"args"`
}

// AuthMethodsFor 返回到该客户端可用的鉴权方式。
func AuthMethodsFor(capabilities *ClientCapabilities) []AuthMethod {
	if capabilities == nil || capabilities.Auth == nil || !capabilities.Auth.Terminal {
		return []AuthMethod{}
	}
	return []AuthMethod{{
		ID:          TNTSetupAuthMethodID,
		Name:        "Configure TNT",
		Description: "Open TNT in a terminal to configure a model and credentials",
		Type:        "terminal",
		Args:        []string{},
	}}
}
