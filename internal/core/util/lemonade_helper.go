// Lemonade 本地模型服务探测与启动辅助。
//
// 来源：core/util/lemonadeHelper.ts
package util

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// IsLemonadeInstalled 检测本机是否已安装 Lemonade：
// Windows 查 lemonade-server 命令，Linux 访问本地健康检查端点。
func IsLemonadeInstalled() bool {
	if runtime.GOOS == "windows" {
		_, err := exec.LookPath("lemonade-server")
		return err == nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:8000/api/v1/health", nil)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return false
	}
	var data struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return false
	}
	return data.Status == "ok"
}

// StartLocalLemonade 尝试启动 Lemonade：Linux 提示手动启动，Windows 在终端里执行 serve。
func StartLocalLemonade(ctx context.Context, ide core.IDE) (any, error) {
	var startCommand string
	switch runtime.GOOS {
	case "linux":
		return ide.ShowToast(ctx, "info", "Please start Lemonade manually. Visit https://lemonade-server.ai for instructions.")
	case "windows":
		startCommand = "lemonade-server serve\n"
	default:
		return ide.ShowToast(ctx, "error", "Cannot start Lemonade: platform not supported!")
	}

	if startCommand != "" {
		return nil, ide.RunCommand(ctx, startCommand, &core.TerminalOptions{
			ReuseTerminal: true,
			TerminalName:  "Start Lemonade",
		})
	}
	return nil, nil
}
