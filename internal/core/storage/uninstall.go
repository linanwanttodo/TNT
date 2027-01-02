// CLI 卸载的计划与执行：默认只删已安装程序（保留设置与历史），
// purge 删除整个状态目录（含配置）。
// 来源：core/storage/uninstall.ts
package storage

import (
	"errors"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// UninstallOptions 是卸载计划参数。
type UninstallOptions struct {
	Root     string
	Home     string
	Platform string
	Env      map[string]string
	Purge    bool
}

// UninstallPath 是计划中要检查/删除的路径。
type UninstallPath struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

// UninstallPlan 是卸载计划。
type UninstallPlan struct {
	Root          string          `json:"root"`
	Purge         bool            `json:"purge"`
	InstallDirs   []UninstallPath `json:"installDirs"`
	BinLinks      []UninstallPath `json:"binLinks"`
	DataRoot      string          `json:"dataRoot"`
	DataBytes     int64           `json:"dataBytes"`
	DataFileCount int             `json:"dataFileCount"`
}

// UninstallRemoved 是被删除的一项。
type UninstallRemoved struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// UninstallError 是删除失败项。
type UninstallError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// UninstallResult 是卸载结果。
type UninstallResult struct {
	Removed       []UninstallRemoved `json:"removed"`
	KeptDataBytes int64              `json:"keptDataBytes"`
	Errors        []UninstallError   `json:"errors"`
}

func envOr(env map[string]string, name, fallback string) string {
	if value := env[name]; value != "" {
		return value
	}
	return fallback
}

// PlanUninstall 计算卸载计划。
func PlanUninstall(options UninstallOptions) UninstallPlan {
	home := options.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	root := options.Root
	if root == "" {
		root = filepath.Join(home, ".tnt")
	}
	platform := options.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	env := options.Env
	if env == nil {
		env = map[string]string{}
	}
	binDir := envOr(env, "TNT_CLI_BIN_DIR", filepath.Join(home, ".local", "bin"))
	installDirs := []string{}
	if platform == "win32" {
		localAppData := envOr(env, "LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
		if cliHome := env["TNT_CLI_HOME"]; cliHome != "" {
			installDirs = append(installDirs, cliHome)
		} else {
			installDirs = append(installDirs, filepath.Join(localAppData, "tnt", "cli"))
		}
	} else {
		if cliHome := env["TNT_CLI_HOME"]; cliHome != "" {
			installDirs = append(installDirs, cliHome)
		} else {
			installDirs = append(installDirs, filepath.Join(root, "cli"))
		}
		installDirs = append(installDirs, filepath.Join(home, ".local", "share", "tnt-cli"))
	}
	uniqueInstallDirs := []string{}
	seen := map[string]bool{}
	for _, installDir := range installDirs {
		if filepath.Clean(installDir) == filepath.Clean(root) {
			continue
		}
		if seen[installDir] {
			continue
		}
		seen[installDir] = true
		uniqueInstallDirs = append(uniqueInstallDirs, installDir)
	}
	binLinks := []string{}
	if platform == "win32" {
		for _, installDir := range uniqueInstallDirs {
			binLinks = append(binLinks, filepath.Join(installDir, "tnt.cmd"))
		}
	} else {
		binLinks = append(binLinks, filepath.Join(binDir, "tnt"))
	}
	files := []StorageFileEntry{}
	for _, file := range ListStorageFiles(root) {
		if file.Category != CategoryInstall {
			files = append(files, file)
		}
	}
	var dataBytes int64
	for _, file := range files {
		dataBytes += file.SizeBytes
	}
	plan := UninstallPlan{
		Root:          root,
		Purge:         options.Purge,
		DataRoot:      root,
		DataBytes:     dataBytes,
		DataFileCount: len(files),
	}
	for _, installDir := range uniqueInstallDirs {
		plan.InstallDirs = append(plan.InstallDirs, UninstallPath{Path: installDir, Exists: pathExists(installDir)})
	}
	seenLinks := map[string]bool{}
	for _, link := range binLinks {
		if seenLinks[link] {
			continue
		}
		seenLinks[link] = true
		plan.BinLinks = append(plan.BinLinks, UninstallPath{Path: link, Exists: pathExists(link)})
	}
	return plan
}

func assertSafeDataRoot(root string) error {
	resolved := filepath.Clean(root)
	home, _ := os.UserHomeDir()
	home = filepath.Clean(home)
	volume := filepath.VolumeName(resolved) + string(filepath.Separator)
	if resolved == filepath.Clean(volume) || resolved == home || len(resolved) < 4 {
		return errors.New(i18n.T("storage.unsafeRoot", map[string]any{"root": resolved}))
	}
	return nil
}

// RunUninstall 执行卸载计划。
func RunUninstall(plan UninstallPlan, dryRun bool) UninstallResult {
	result := UninstallResult{Removed: []UninstallRemoved{}, Errors: []UninstallError{}}
	remove := func(target, kind string) {
		if dryRun {
			result.Removed = append(result.Removed, UninstallRemoved{Path: target, Kind: kind})
			return
		}
		if err := os.RemoveAll(target); err != nil {
			result.Errors = append(result.Errors, UninstallError{Path: target, Message: err.Error()})
			return
		}
		result.Removed = append(result.Removed, UninstallRemoved{Path: target, Kind: kind})
	}
	for _, link := range plan.BinLinks {
		if link.Exists {
			remove(link.Path, "bin")
		}
	}
	for _, installDir := range plan.InstallDirs {
		if installDir.Exists {
			remove(installDir.Path, "install")
		}
	}
	if plan.Purge {
		if err := assertSafeDataRoot(plan.Root); err != nil {
			result.Errors = append(result.Errors, UninstallError{Path: plan.Root, Message: err.Error()})
		} else if pathExists(plan.Root) {
			remove(plan.Root, "data")
		}
	} else {
		result.KeptDataBytes = plan.DataBytes
	}
	return result
}

// FormatUninstallPlan 把计划渲染为多行文本。
func FormatUninstallPlan(plan UninstallPlan) string {
	lines := []string{}
	lines = append(lines, i18n.T("storage.uninstall.stateDir", map[string]any{"root": plan.Root}))
	if plan.Purge {
		lines = append(lines, i18n.T("storage.uninstall.modePurge", nil))
	} else {
		lines = append(lines, i18n.T("storage.uninstall.modeKeep", nil))
	}
	lines = append(lines, i18n.T("storage.uninstall.willRemove", nil))
	installDirs := []UninstallPath{}
	for _, entry := range plan.InstallDirs {
		if entry.Exists {
			installDirs = append(installDirs, entry)
		}
	}
	binLinks := []UninstallPath{}
	for _, entry := range plan.BinLinks {
		if entry.Exists {
			binLinks = append(binLinks, entry)
		}
	}
	if len(installDirs) == 0 && len(binLinks) == 0 {
		lines = append(lines, i18n.T("storage.uninstall.noProgram", nil))
	}
	for _, installDir := range installDirs {
		lines = append(lines, i18n.T("storage.uninstall.installLine", map[string]any{"path": installDir.Path}))
	}
	for _, link := range binLinks {
		lines = append(lines, i18n.T("storage.uninstall.commandLine", map[string]any{"path": link.Path}))
	}
	if plan.Purge {
		lines = append(lines, i18n.T("storage.uninstall.dataLine", map[string]any{"path": plan.DataRoot, "files": plan.DataFileCount, "size": FormatStorageBytes(plan.DataBytes)}))
	} else {
		lines = append(lines, i18n.T("storage.uninstall.kept", map[string]any{"path": plan.DataRoot, "files": plan.DataFileCount, "size": FormatStorageBytes(plan.DataBytes)}))
		lines = append(lines, i18n.T("storage.uninstall.purgeHint", nil))
	}
	return strings.Join(lines, "\n")
}
