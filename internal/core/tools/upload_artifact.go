// 文件用途：UploadArtifact 工具：把截图/视频/日志复制到当前会话的 artifacts 目录，
// 校验扩展名、单文件 50MB 与会话 500MB 上限，临时文件 + rename 拷贝避免半截文件。
//
// 来源：core/tools/uploadArtifact.ts
package tools

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	maxArtifactBytes = 50 * 1024 * 1024
	maxSessionBytes  = 500 * 1024 * 1024
)

// CurrentEngineSessionIDProvider 是 core/engine/context.ts currentEngineSessionId 的注入点。
// shortcut: core/engine/context.ts（batch 07）尚未落盘；落盘后接到 currentEngineSessionId。
var CurrentEngineSessionIDProvider func() string

func uploadArtifactEngineSessionID() string {
	if CurrentEngineSessionIDProvider == nil {
		return ""
	}
	return CurrentEngineSessionIDProvider()
}

// allowedArtifactExtensions 是审核方可实际打开的扩展名。
var allowedArtifactExtensions = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {},
	".mp4": {}, ".mov": {}, ".avi": {}, ".webm": {},
	".log": {}, ".txt": {}, ".json": {}, ".xml": {}, ".csv": {}, ".html": {},
}

func bytesInDir(dir, except string) (int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		if full == except {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total, nil
}

// uploadArtifactTool 是 UploadArtifact 工具定义。
var uploadArtifactTool = &Tool{
	Name:        "UploadArtifact",
	DisplayName: "Upload Artifact",
	Description: "Copy a file (screenshot, video, log) into the current session's artifacts so the user can open it. Supported: images (png, jpg, jpeg, gif, webp), videos (mp4, mov, avi, webm), and text files (log, txt, json, xml, csv, html). Maximum file size: 50MB, maximum session total: 500MB. An artifact with the same name is replaced.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filePath"},
		Properties: map[string]ParameterSchema{
			"filePath": {
				Type:        "string",
				Description: "Absolute path to the file to save (e.g., /tmp/screenshot.png)",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		rawPath, _ := args["filePath"].(string)
		trimmedPath := strings.TrimSpace(rawPath)
		if trimmedPath == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "filePath is required to save an artifact.")
		}
		if _, err := os.Stat(trimmedPath); err != nil {
			if os.IsNotExist(err) {
				return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("File not found: %s", trimmedPath))
			}
			return nil, err
		}
		stats, err := os.Stat(trimmedPath)
		if err != nil {
			return nil, err
		}
		if !stats.Mode().IsRegular() {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Not a file: %s", trimmedPath))
		}

		filename := filepath.Base(trimmedPath)
		extension := strings.ToLower(filepath.Ext(filename))
		if _, ok := allowedArtifactExtensions[extension]; !ok {
			label := extension
			if label == "" {
				label = filename
			}
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf(
				"File type not supported: %s. Only images (png, jpg, jpeg, gif, webp), videos (mp4, mov, avi, webm), and text files (log, txt, json, xml, csv, html) can be saved as artifacts.", label))
		}

		sizeMB := fmt.Sprintf("%.2f", float64(stats.Size())/(1024*1024))
		if stats.Size() > maxArtifactBytes {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf(
				"File is too large (%s MB). Maximum allowed size is 50MB. Consider compressing the file or splitting it into smaller parts.", sizeMB))
		}

		dir, err := EnsureSessionScopedDir("artifacts", uploadArtifactEngineSessionID())
		if err != nil {
			return nil, err
		}
		// basename() 本身不能穿越，目标路径仍然锚定在解析时的 artifacts 目录内。
		target, err := resolveWithinPath(dir, filename)
		if err != nil {
			return nil, err
		}
		existingBytes, _ := bytesInDir(dir, target)
		if stats.Size()+existingBytes > maxSessionBytes {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified,
				"Session artifacts are at their 500MB limit. Delete a session you no longer need, or save fewer files.")
		}

		// 先拷到临时名再改名覆盖：中途崩溃不会留下带着最终名字的半截文件。
		partial := fmt.Sprintf("%s.%d.partial", target, os.Getpid())
		if err := copyFile(trimmedPath, partial); err != nil {
			_ = os.Remove(partial)
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Failed to save artifact: %s", err.Error()))
		}
		if err := os.Rename(partial, target); err != nil {
			_ = os.Remove(partial)
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Failed to save artifact: %s", err.Error()))
		}

		util.GetLogger().Info(fmt.Sprintf("Saved artifact: %s (%s MB)", filename, sizeMB))
		return fmt.Sprintf("Artifact saved: %s (%s MB).", util.ToDisplayPath(target), sizeMB), nil
	},
}

func copyFile(source, destination string) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return errors.New(err.Error())
	}
	return nil
}

// UploadArtifactTool 导出 UploadArtifact 工具（对应 TS 的 uploadArtifactTool）。
var UploadArtifactTool = uploadArtifactTool
