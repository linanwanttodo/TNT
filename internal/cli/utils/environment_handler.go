// 查找并执行项目 `.tnt/environment.json` 里的 install 安装脚本。
// 脚本按产品设计是 shell 脚本：通过固定的 shell 二进制执行，其它输入不会进入该子进程。
//
// 来源：extensions/cli/src/utils/environmentHandler.ts
package utils

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// EnvironmentConfig 是 environment.json 的内容。
type EnvironmentConfig struct {
	Install string `json:"install"`
}

const (
	environmentFileName = "environment.json"
)

var environmentSearchPaths = []string{".tnt"}

// shellInvocationFor 返回执行脚本的固定 shell 命令与参数（Windows 用 cmd.exe，其它用 /bin/sh）。
func shellInvocationFor(script string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd.exe", []string{"/d", "/s", "/c", script}
	}
	return "/bin/sh", []string{"-c", script}
}

func findEnvironmentFile() *EnvironmentConfig {
	root := coreutil.WorkspaceRoot(context.Background())
	for _, searchPath := range environmentSearchPaths {
		environmentPath := filepath.Join(root, searchPath, environmentFileName)
		if _, err := os.Stat(environmentPath); err != nil {
			continue
		}
		content, err := os.ReadFile(environmentPath)
		if err != nil {
			coreutil.Logger.Error("Failed to parse environment.json at " + environmentPath + ": " + coreutils.FormatError(err))
			return nil
		}
		var config EnvironmentConfig
		if err := json.Unmarshal(content, &config); err != nil {
			coreutil.Logger.Error("Failed to parse environment.json at " + environmentPath + ": " + coreutils.FormatError(err))
			return nil
		}
		coreutil.Logger.Debug("Found environment.json at: " + environmentPath)
		return &config
	}

	coreutil.Logger.Debug("No environment.json file found")
	return nil
}

// RunEnvironmentInstall 执行 environment.json 里的安装脚本（若存在）；失败时返回错误。
func RunEnvironmentInstall() error {
	environmentConfig := findEnvironmentFile()
	if environmentConfig == nil || environmentConfig.Install == "" {
		coreutil.Logger.Debug("No install script found in environment.json, skipping...")
		return nil
	}

	installScript := environmentConfig.Install
	coreutil.Logger.Debug("\nRunning environment install script: " + installScript)

	file, args := shellInvocationFor(installScript)
	cmd := exec.Command(file, args...)
	cmd.Dir = coreutil.WorkspaceRoot(context.Background())
	if _, err := cmd.CombinedOutput(); err != nil {
		detail := coreutils.FormatError(err)
		coreutil.Logger.Error("Environment install script failed: " + detail)
		return errors.New("Failed to run environment install script: " + detail)
	}

	coreutil.Logger.Debug("✓ Environment install script completed successfully")
	return nil
}

// RunEnvironmentInstallSafe 与 RunEnvironmentInstall 相同，但不把错误抛给调用方，避免阻塞启动。
func RunEnvironmentInstallSafe() {
	environmentConfig := findEnvironmentFile()
	if environmentConfig == nil || environmentConfig.Install == "" {
		coreutil.Logger.Debug("No install script to run")
		return
	}

	coreutil.Logger.Debug("Running environment install script in background...")
	if err := RunEnvironmentInstall(); err != nil {
		coreutil.Logger.Error("Warning: Environment install script failed: " + coreutils.FormatError(err))
		coreutil.Logger.Error("Server will continue to run without the install script.")
		return
	}
	coreutil.Logger.Debug("✓ Environment install script completed successfully")
}

// GetEnvironmentConfig 返回 environment.json 配置；不存在或解析失败时返回 nil。
func GetEnvironmentConfig() *EnvironmentConfig {
	return findEnvironmentFile()
}
