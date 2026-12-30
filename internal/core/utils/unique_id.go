// 用户/机器唯一标识：优先取 TNT_USER_ID，否则读取本机 machine id，并在进程内缓存。
// 来源：core/utils/uniqueId.ts
package utils

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

var (
	uniqueIDMu sync.Mutex
	uniqueID   string
)

// GetUniqueId 返回当前用户/机器的唯一标识。
// 与 TS 一致：一旦解析出非空值就缓存；退役的 CONTINUE_USER_ID 不再读取。
func GetUniqueId() string {
	uniqueIDMu.Lock()
	defer uniqueIDMu.Unlock()
	if uniqueID == "" {
		uniqueID = os.Getenv("TNT_USER_ID")
		if uniqueID == "" {
			uniqueID = machineID()
		}
	}
	return uniqueID
}

// machineID 是 node-machine-id 的本地替代：Linux 读 machine-id，
// macOS 读 IOPlatformUUID，Windows 读注册表 MachineGuid，失败回退主机名。
// shortcut: 未做 node-machine-id 的 DMI/产品 UUID 多源重试，取不到时回退 hostname。
func machineID() string {
	switch runtime.GOOS {
	case "linux":
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
			if id := readTrimmedFile(p); id != "" {
				return id
			}
		}
	case "darwin":
		if out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if idx := strings.Index(line, "IOPlatformUUID"); idx >= 0 {
					if parts := strings.Split(line, `"`); len(parts) >= 4 {
						if id := strings.TrimSpace(parts[3]); id != "" {
							return id
						}
					}
				}
			}
		}
	case "windows":
		if out, err := exec.Command("reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 3 && fields[0] == "MachineGuid" {
					return fields[2]
				}
			}
		}
	}
	host, _ := os.Hostname()
	return host
}

func readTrimmedFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
