// 编辑后诊断：用配置好的语言服务器跑一遍刚改过的文件并返回它们的报告。
// 这里任何失败都不能让编辑失败：服务器缺失、很慢或坏掉都保持工具结果原样。
//
// 来源：core/stream/postEditDiagnostics.ts
package stream

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// editedArgument 是成功运行会改动文件的工具及其参数键。
var editedArgument = map[string]string{
	"Write":      "filepath",
	"Edit":       "file_path",
	"MultiEdit":  "file_path",
	"ApplyPatch": "patch",
}

const (
	maxDiagnosticFiles     = 3
	maxDiagnostics         = 20
	maxDiagnosticLineChars = 300
)

// DiagnosticManager 是语言服务器管理器的诊断接口。
type DiagnosticManager interface {
	EnsureStarted(ctx context.Context, rootPath string, filePath string) (int, error)
	CollectDiagnostics(ctx context.Context, filePath string) ([]tools.LSPDiagnostic, error)
}

// GetLspManagerHook 返回当前语言服务器管理器（core/lsp/manager.ts，batch 12）。
// shortcut: core/lsp/manager（batch 12）未落盘，默认 nil（无诊断）；落盘后由它接管。
var GetLspManagerHook = func(ctx context.Context) DiagnosticManager { return nil }

// EditedPaths 返回成功调用改到的文件（按各工具命名参数的形状）。
func EditedPaths(toolName string, args map[string]any) []string {
	key, ok := editedArgument[toolName]
	if args == nil || !ok {
		return nil
	}
	if toolName == "ApplyPatch" {
		patch, ok := args["patch"].(string)
		if !ok {
			return nil
		}
		files, err := tools.ParseApplyPatch(patch)
		if err != nil {
			return nil
		}
		seen := map[string]bool{}
		paths := []string{}
		for _, file := range files {
			if !seen[file.Path] {
				seen[file.Path] = true
				paths = append(paths, file.Path)
			}
		}
		return paths
	}
	if key == "patch" {
		return nil
	}
	value, ok := args[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	return []string{value}
}

func boundedDiagnosticLine(line string) string {
	runes := []rune(line)
	if len(runes) > maxDiagnosticLineChars {
		return string(runes[:maxDiagnosticLineChars]) + "..."
	}
	return line
}

// CollectPostEditDiagnostics 在改动过的文件上收集诊断；失败返回 nil，不让编辑失败。
func CollectPostEditDiagnostics(ctx context.Context, paths []string, manager DiagnosticManager, root string) *string {
	seen := map[string]bool{}
	files := []string{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		files = append(files, p)
		if len(files) >= maxDiagnosticFiles {
			break
		}
	}
	if len(files) == 0 {
		return nil
	}
	if manager == nil {
		return nil
	}
	if root == "" {
		root = coreutil.WorkspaceRoot(ctx)
	}

	lines := []string{}
	for _, file := range files {
		absolute := file
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, file)
		}
		absolute = filepath.Clean(absolute)
		running, err := manager.EnsureStarted(ctx, root, absolute)
		if err == nil && running == 0 {
			continue
		}
		if err != nil {
			coreutil.SessionLog.Debug("Post-edit diagnostics failed", map[string]any{"error": err.Error()})
			return nil
		}
		diagnostics, err := manager.CollectDiagnostics(ctx, absolute)
		if err != nil {
			coreutil.SessionLog.Debug("Post-edit diagnostics failed", map[string]any{"error": err.Error()})
			return nil
		}
		room := maxDiagnostics - len(lines)
		if room > len(diagnostics) {
			room = len(diagnostics)
		}
		for _, diagnostic := range diagnostics[:room] {
			lines = append(lines, boundedDiagnosticLine(tools.FormatDiagnostic(file, diagnostic)))
		}
		if len(lines) >= maxDiagnostics {
			break
		}
	}
	if len(lines) == 0 {
		return nil
	}
	message := "Diagnostics after this edit (" + itoa(len(lines)) + "):\n" + strings.Join(lines, "\n")
	return &message
}

// PostEditDiagnostics 是执行器入口：只有成功的文件改动类工具会走到这里。
func PostEditDiagnostics(ctx context.Context, toolName string, args map[string]any) *string {
	paths := EditedPaths(toolName, args)
	if len(paths) == 0 {
		return nil
	}
	return CollectPostEditDiagnostics(ctx, paths, GetLspManagerHook(ctx), "")
}
