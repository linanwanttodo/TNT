// 上下文提供者基类：description 暴露、默认空子菜单、弃用文案与敏感文件拒绝。
//
// 来源：core/context/index.ts
package context

import (
	"context"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// BaseContextProvider 是所有上下文提供者共用的基类。
// 各提供者以嵌入方式复用 Description / LoadSubmenuItems / RedactSecurityConcern。
type BaseContextProvider struct {
	Options     map[string]any
	description core.ContextProviderDescription
}

// NewBaseContextProvider 用选项与描述构造成员基类。
func NewBaseContextProvider(options map[string]any, description core.ContextProviderDescription) *BaseContextProvider {
	if options == nil {
		options = map[string]any{}
	}
	return &BaseContextProvider{Options: options, description: description}
}

// Description 返回提供者描述。
func (p *BaseContextProvider) Description() core.ContextProviderDescription {
	return p.description
}

// LoadSubmenuItems 默认没有子菜单条目。
func (p *BaseContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	return []core.ContextSubmenuItem{}, nil
}

// DeprecationMessage 默认没有弃用提示。
func (p *BaseContextProvider) DeprecationMessage() *string {
	return nil
}

// RedactSecurityConcern 对可能含凭据的路径返回拒绝条目；安全路径返回 nil。
// 检查发生在读取之前，任何提供者都无法半途漏掉。
func (p *BaseContextProvider) RedactSecurityConcern(uri, description, name string) *core.ContextItem {
	if !IsSecurityConcern(uri) {
		return nil
	}
	itemName := name
	if itemName == "" {
		itemName = description
	}
	return &core.ContextItem{
		Name:        itemName,
		Description: description,
		Content:     "Content redacted, this file cannot be viewed for security reasons",
		URI:         &core.ContextItemUri{Type: "file", Value: uri},
	}
}

// shortcut: core/indexing/ignore.ts（batch 12）未落盘；
// 这里内联默认安全忽略模式，落盘后改为调用 ignore 包的 isSecurityConcern。
var defaultSecurityIgnoreFiletypes = []string{
	"*.env", "*.env.*", ".env*", "config.json", "config.yaml", "config.yml",
	"settings.json", "appsettings.json", "appsettings.*.json",
	"*.key", "*.pem", "*.p12", "*.pfx", "*.crt", "*.cer", "*.jks",
	"*.keystore", "*.truststore",
	"*.db", "*.sqlite", "*.sqlite3", "*.mdb", "*.accdb",
	"*.secret", "*.secrets", "auth.json", "*.token",
	"*.bak", "*.backup", "*.old", "*.orig",
	"docker-compose.override.yml", "docker-compose.override.yaml",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "*.ppk", "*.gpg",
}

var defaultSecurityIgnoreDirs = []string{
	".env", "env", ".aws", ".gcp", ".azure", ".kube", ".docker",
	"secrets", ".secrets", "private", ".private", "certs", "certificates",
	"keys", ".ssh", ".gnupg", ".gpg", "tmp/secrets", "temp/secrets", ".tmp",
}

// IsSecurityConcern 判断路径是否命中默认安全忽略模式（文件类型或目录）。
func IsSecurityConcern(filePathOrURI string) bool {
	if filePathOrURI == "" {
		return false
	}
	filePath := filePathOrURI
	if strings.HasPrefix(filePath, "file://") {
		if parsed, err := url.Parse(filePath); err == nil {
			filePath = parsed.Path
		}
	}
	if filepath.IsAbs(filePath) {
		dir := filepath.Base(filepath.Dir(filePath))
		base := filepath.Base(filePath)
		if dir != "" && dir != "." && dir != string(filepath.Separator) {
			filePath = dir + "/" + base
		} else {
			filePath = base
		}
	}
	if filePath == "" {
		return false
	}
	segments := strings.Split(strings.ReplaceAll(filePath, "\\", "/"), "/")
	for _, segment := range segments {
		for _, dir := range defaultSecurityIgnoreDirs {
			if segment == dir {
				return true
			}
		}
	}
	joined := strings.Join(segments, "/")
	for _, dir := range defaultSecurityIgnoreDirs {
		if dir == "tmp/secrets" || dir == "temp/secrets" {
			if joined == dir || strings.HasPrefix(joined, dir+"/") {
				return true
			}
		}
	}
	base := segments[len(segments)-1]
	for _, pattern := range defaultSecurityIgnoreFiletypes {
		if matched, _ := path.Match(pattern, base); matched {
			return true
		}
	}
	return false
}
