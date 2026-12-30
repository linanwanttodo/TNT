// OS 上下文提供者：告知模型当前操作系统与 CPU 架构。
//
// 来源：core/context/providers/OSContextProvider.ts
package providers

import (
	"context"
	"fmt"
	"runtime"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// OSContextProvider 提供操作系统信息。
type OSContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var osDescription = core.ContextProviderDescription{
	Title:        "os",
	DisplayTitle: "Operating System",
	Description:  "Operating system and CPU Information.",
	Type:         core.ContextProviderTypeNormal,
}

// NewOSContextProvider 创建 os 提供者。
func NewOSContextProvider(options map[string]any) *OSContextProvider {
	return &OSContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, osDescription),
	}
}

// nodePlatformName 把 Go 的 GOOS 映射成 Node os.platform() 的名字，保证文案一致。
func nodePlatformName(goos string) string {
	switch goos {
	case "windows":
		return "win32"
	case "darwin":
		return "darwin"
	case "linux":
		return "linux"
	case "freebsd":
		return "freebsd"
	case "openbsd":
		return "openbsd"
	case "js":
		return "wasm"
	default:
		return goos
	}
}

// nodeArchName 把 Go 的 GOARCH 映射成 Node os.arch() 的名字。
func nodeArchName(goarch string) string {
	switch goarch {
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	case "arm":
		return "arm"
	case "arm64":
		return "arm64"
	default:
		return goarch
	}
}

// GetContextItems 返回系统信息条目。
func (p *OSContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	platform := nodePlatformName(runtime.GOOS)
	cpu := nodeArchName(runtime.GOARCH)
	displayPlatform := platform
	if platform == "win32" {
		displayPlatform = "Windows"
	}
	return []core.ContextItem{{
		Description: "Your operating system and CPU",
		Content:     fmt.Sprintf("I am running %s on %s.", displayPlatform, cpu),
		Name:        "Operating System",
	}}, nil
}
