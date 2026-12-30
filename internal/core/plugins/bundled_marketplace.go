// TNT 内置市场与捆绑的 lsp 插件：首次使用时把市场清单与插件树写入插件目录，
// 让 /plugins 能像其它目录一样列出并安装它。
//
// 来源：core/plugins/bundledMarketplace.ts
package plugins

import (
	"os"
	"path/filepath"
)

const (
	// BuiltinMarketplaceName 是 TNT 内置市场名。
	BuiltinMarketplaceName = "tnt"
	// BundledLSPPluginName 是捆绑的 lsp 插件名。
	BundledLSPPluginName = "lsp"
	// BundledLSPPluginVersion 是捆绑的 lsp 插件版本。
	BundledLSPPluginVersion = "1.0.0"
)

const bundledLSPDescription = "Language server presets for TypeScript/JavaScript, Python, Go, Rust, C/C++, Java and more. Servers start only when the binary is on PATH and the project has a matching root marker."

func builtinMarketplaceRoot() string {
	return filepath.Join(GetPluginsDirectory(), "marketplaces", BuiltinMarketplaceName)
}

func writeIfChanged(file, content string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if existing, err := os.ReadFile(file); err == nil && string(existing) == content {
		return nil
	}
	return os.WriteFile(file, []byte(content), 0o644)
}

func bundledMarketplaceEntry() MarketplacePluginEntry {
	source := "./plugins/" + BundledLSPPluginName
	return MarketplacePluginEntry{
		Name:           BundledLSPPluginName,
		Source:         PluginSource{RawString: &source},
		Version:        BundledLSPPluginVersion,
		DisplayName:    "LSP Language Servers",
		Description:    bundledLSPDescription,
		Category:       "development",
		Tags:           []string{"lsp", "language-server", "typescript", "python", "go", "rust"},
		ComponentTypes: []string{"lspServers"},
		Author:         &MarketplaceAuthor{Name: "TNT"},
	}
}

// GetBuiltinMarketplaceRecord 把内置市场与 lsp 插件树写入磁盘（仅在内容变化时写），
// 并返回注册表形状的记录。
func GetBuiltinMarketplaceRecord() KnownMarketplace {
	root := builtinMarketplaceRoot()
	manifestPath := filepath.Join(root, ".claude-plugin", "marketplace.json")
	manifest := MarketplaceManifest{
		Name:     BuiltinMarketplaceName,
		Owner:    MarketplaceAuthor{Name: "TNT"},
		Metadata: &MarketplaceMetadata{Description: "Plugins bundled with TNT"},
		Plugins:  []MarketplacePluginEntry{bundledMarketplaceEntry()},
	}
	if encoded, err := marshalJSONPretty(manifest); err == nil {
		_ = writeIfChanged(manifestPath, string(encoded))
	}

	pluginRoot := filepath.Join(root, "plugins", BundledLSPPluginName)
	pluginManifest := filepath.Join(pluginRoot, ".claude-plugin", "plugin.json")
	manifestVals := struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		LSPServers  string `json:"lspServers"`
	}{
		Name:        BundledLSPPluginName,
		Version:     BundledLSPPluginVersion,
		Description: bundledLSPDescription,
		LSPServers:  "./lsp.json",
	}
	if encoded, err := marshalJSONPretty(manifestVals); err == nil {
		_ = writeIfChanged(pluginManifest, string(encoded))
	}
	if encoded, err := marshalJSONPretty(BundledLSPServers); err == nil {
		_ = writeIfChanged(filepath.Join(pluginRoot, "lsp.json"), string(encoded))
	}

	return KnownMarketplace{
		Source:          MarketplaceSource{Source: "directory", Path: root},
		InstallLocation: manifestPath,
		LastUpdated:     "built-in",
	}
}

// GetBuiltinMarketplaceCatalog 返回界面与搜索消费的内置目录。
func GetBuiltinMarketplaceCatalog() CatalogEntry {
	return CatalogEntry{
		Marketplace: BuiltinMarketplaceName,
		Plugins:     []MarketplacePluginEntry{bundledMarketplaceEntry()},
	}
}

// GetMarketplaceRecord 返回一条市场记录；已知注册表没有时按名字回退到内置市场。
func GetMarketplaceRecord(name string) (*KnownMarketplace, error) {
	known, err := LoadKnownMarketplaces()
	if err != nil {
		return nil, err
	}
	if record, ok := known[name]; ok {
		return &record, nil
	}
	if name == BuiltinMarketplaceName {
		record := GetBuiltinMarketplaceRecord()
		return &record, nil
	}
	return nil, nil
}
