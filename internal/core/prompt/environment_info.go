// 易变环境块所需的本机信息：主机名、操作系统与电池。
// 所有值只从本机读取并渲染进提示词，不发送到别处。
//
// 来源：core/prompt/environmentInfo.ts
package prompt

import (
	"os"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MachineInfo 是本机信息。
type MachineInfo struct {
	Hostname string
	OS       string
	Battery  *util.BatteryStatus
}

// ReadMachineInfo 读取本机信息；读取失败时对应字段留空。
func ReadMachineInfo() MachineInfo {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}
	osLabel := strings.TrimSpace(osType() + " " + osRelease())
	return MachineInfo{
		Hostname: hostname,
		OS:       osLabel,
		Battery:  util.ReadBatteryStatus(""),
	}
}

func osType() string {
	switch runtime.GOOS {
	case "linux":
		return "Linux"
	case "darwin":
		return "Darwin"
	case "windows":
		return "Windows_NT"
	default:
		return runtime.GOOS
	}
}

// osRelease 读取内核版本；非 Linux 平台没有零依赖的等价 API。
// shortcut: 非 Linux 平台 os release 留空，需要在 Darwin/Windows 环境块对齐时补充。
func osRelease() string {
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	return ""
}
