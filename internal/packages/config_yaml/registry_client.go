// 从本地文件系统读取包内容的 Registry 实现：支持 file:// URL、绝对/相对路径与 rootPath 回退。
//
// 相对路径先按 cwd 解析，找不到再锚定到 rootPath，并拒绝 `../` 逃逸出 rootPath 的读取。
//
// 来源：packages/config-yaml/src/registryClient.ts
package config_yaml

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
)

// RegistryClientOptions 是 RegistryClient 的构造选项。
type RegistryClientOptions struct {
	RootPath string
}

// RegistryClient 实现 interfaces.Registry。
type RegistryClient struct {
	rootPath string
}

var _ interfaces.Registry = (*RegistryClient)(nil)

// NewRegistryClient 创建客户端；RootPath 为空表示未提供注册表根目录。
func NewRegistryClient(options RegistryClientOptions) *RegistryClient {
	return &RegistryClient{rootPath: options.RootPath}
}

// GetContent 返回包标识对应的文件内容。
func (c *RegistryClient) GetContent(id interfaces.PackageIdentifier) (string, error) {
	// 预读内容优先：WSL 下的 vscode-remote:// URI 无法走本地 fs 读取。
	if id.URIType == interfaces.URITypeFile && id.Content != nil {
		return *id.Content, nil
	}

	switch id.URIType {
	case interfaces.URITypeFile:
		return c.getContentFromFilePath(id.FileURI)
	case interfaces.URITypeSlug:
		return "", errors.New("Slug-based package resolution is not supported")
	default:
		return "", fmt.Errorf("Unknown package identifier type: %s", id.URIType)
	}
}

func (c *RegistryClient) getContentFromFilePath(rawPath string) (string, error) {
	if strings.HasPrefix(rawPath, "file://") {
		local, err := fileURLToPath(rawPath)
		if err != nil {
			return "", err
		}
		return readFileUTF8(local)
	}
	if filepath.IsAbs(rawPath) {
		return readFileUTF8(rawPath)
	}

	// 相对路径：先按当前工作目录解析。
	resolvedPath, err := filepath.Abs(rawPath)
	if err == nil {
		if _, statErr := os.Stat(resolvedPath); statErr == nil {
			return readFileUTF8(resolvedPath)
		}
	}
	// 回退到 rootPath，且读取不能越出 rootPath。
	if c.rootPath != "" {
		root, err := filepath.Abs(c.rootPath)
		if err != nil {
			return "", err
		}
		rooted := filepath.Clean(filepath.Join(root, rawPath))
		if rooted != root && !strings.HasPrefix(rooted, root+string(filepath.Separator)) {
			return "", fmt.Errorf("Package file path escapes the registry root: %s", rawPath)
		}
		return readFileUTF8(rooted)
	}
	return "", errors.New("No rootPath provided for relative file path")
}

func readFileUTF8(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// fileURLToPath 把 file:// URL 转为本地路径，兼容 Windows 的 file:///C:/path 形式。
func fileURLToPath(fileURL string) (string, error) {
	parsed, err := url.Parse(fileURL)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "file" {
		return "", fmt.Errorf("invalid file URL: %s", fileURL)
	}
	path := parsed.Path
	if parsed.Host != "" && parsed.Host != "localhost" {
		// file://C:/... 的 host 是盘符，需要拼回路径。
		if runtime.GOOS == "windows" && len(parsed.Host) == 2 && parsed.Host[1] == ':' {
			path = parsed.Host + path
		} else {
			path = "//" + parsed.Host + path
		}
	}
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path), nil
}
