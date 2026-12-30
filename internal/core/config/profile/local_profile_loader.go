// 本地配置文件 profile 加载器：读取主 config 文件或显式覆盖文件（预读内容可绕过 fs）。
//
// 来源：core/config/profile/LocalProfileLoader.ts
package profile

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

// LocalProfileLoaderID 是本地 profile 的固定 id。
const LocalProfileLoaderID = "local"

// callDoLoadConfig 是测试可替换的加载入口（对应 TS 的 vi.mock("./doLoadConfig")）。
var callDoLoadConfig = DoLoadConfig

// OverrideAssistantFile 是调用方预读的覆盖助手文件（路径 + 内容）。
type OverrideAssistantFile struct {
	Path    string
	Content string
}

// LocalProfileLoader 实现 IProfileLoader，加载本地 config 文件。
type LocalProfileLoader struct {
	ide                   core.IDE
	llmLogger             core.ILLMLogger
	overrideAssistantFile *OverrideAssistantFile
	description           *ProfileDescription
}

// NewLocalProfileLoader 构造加载器并生成初始描述。
func NewLocalProfileLoader(ide core.IDE, llmLogger core.ILLMLogger, overrideAssistantFile *OverrideAssistantFile) *LocalProfileLoader {
	loader := &LocalProfileLoader{
		ide:                   ide,
		llmLogger:             llmLogger,
		overrideAssistantFile: overrideAssistantFile,
	}
	uri := localPathToURI(coreconfig.PrimaryConfigFilePath())
	title := "Main Config"
	id := LocalProfileLoaderID
	if overrideAssistantFile != nil && overrideAssistantFile.Path != "" {
		uri = overrideAssistantFile.Path
		title = getURIPathBasename(overrideAssistantFile.Path)
		id = overrideAssistantFile.Path
	}
	loader.description = &ProfileDescription{
		ID:       id,
		FullSlug: ProfileSlug{},
		IconURL:  "",
		Title:    title,
		URI:      uri,
	}
	return loader
}

// GetDescription 返回 profile 描述。
func (l *LocalProfileLoader) GetDescription() *ProfileDescription { return l.description }

// DoLoadConfig 调用 doLoadConfig 加载本地配置并更新描述。
func (l *LocalProfileLoader) DoLoadConfig(ctx context.Context) (ConfigResult, error) {
	packageIdentifier := PackageIdentifier{
		URIType: "file",
		FileURI: coreconfig.PrimaryConfigFilePath(),
	}
	overridePath := ""
	if l.overrideAssistantFile != nil && l.overrideAssistantFile.Path != "" {
		overridePath = l.overrideAssistantFile.Path
		packageIdentifier.FileURI = overridePath
		content := l.overrideAssistantFile.Content
		packageIdentifier.Content = &content
	}
	result, err := callDoLoadConfig(ctx, DoLoadConfigOptions{
		IDE:                      l.ide,
		LLMLogger:                l.llmLogger,
		ProfileID:                l.description.ID,
		OverrideConfigYamlByPath: overridePath,
		PackageIdentifier:        packageIdentifier,
	})
	if err != nil {
		return result, err
	}
	l.description.Errors = result.Errors
	// 用加载出的配置名更新标题，避免重复读文件并兼容 WSL 路径差异。
	if result.ConfigName != "" {
		l.description.Title = result.ConfigName
	}
	return result, nil
}

// SetIsActive 本地加载器无需响应激活状态变化。
func (l *LocalProfileLoader) SetIsActive(isActive bool) {}

func localPathToURI(path string) string {
	if strings.HasPrefix(path, "file://") {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	return u.String()
}

func getURIPathBasename(uri string) string {
	clean := strings.TrimPrefix(uri, "/")
	clean = strings.TrimSuffix(clean, "/")
	// 对 vscode-remote 等带 scheme 的 URI 只取路径部分。
	if parsed, err := url.Parse(uri); err == nil && parsed.Scheme != "" {
		clean = strings.Trim(parsed.Path, "/")
	}
	parts := strings.Split(clean, "/")
	base := parts[len(parts)-1]
	decoded, err := url.PathUnescape(base)
	if err != nil {
		return base
	}
	return decoded
}

// 局部使用 os 以避免未来文件变动引起未使用导入告警（同时保留本地路径存在性检查能力）。
var _ = os.Stat
