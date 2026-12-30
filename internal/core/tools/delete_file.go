// 文件用途：Delete 工具：把工作区内的文件/目录移入全局回收站（可恢复），
// 拒绝删除工作区根与 .git，目录删除必须显式 recursive: true。
//
// 来源：core/tools/deleteFile.ts
package tools

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// DeletablePath 是校验通过的待删除路径信息。
type DeletablePath struct {
	Absolute    string
	IsDirectory bool
	IsSymlink   bool
}

// AssertDeletablePath 校验待删除路径：必须在工作区内、非根、非 .git、且存在。
func AssertDeletablePath(filepathInput any, root string) (DeletablePath, error) {
	if root == "" {
		root = workspaceRoot()
	}
	raw, ok := filepathInput.(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			"Delete needs a filepath",
			"the path names the file or directory to delete",
			"pass filepath as a string relative to the workspace root",
		))
	}
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		return DeletablePath{}, err
	}
	resolvedRoot = filepath.Clean(resolvedRoot)
	absolute, resolveErr := utils.ResolveWithin(resolvedRoot, raw)
	if resolveErr != nil {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("Delete only removes paths inside the workspace: %s", raw),
			"a path outside the workspace cannot be moved to the workspace trash",
			"pass a path inside the workspace, or remove a file elsewhere with Bash",
		))
	}
	if absolute == resolvedRoot {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			"Refusing to delete the workspace root.",
			"deleting the whole workspace is never a single-file operation",
			"name a file or a subdirectory inside the workspace instead",
		))
	}
	// 先判归属再触碰路径：工作区外的路径即使不存在也应作为“越界”被拒绝。
	if !isWithinWorkspace(filepath.Dir(absolute), resolvedRoot) {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("Delete only removes paths inside the workspace: %s", raw),
			"a path outside the workspace cannot be moved to the workspace trash",
			"pass a path inside the workspace, or remove a file elsewhere with Bash",
		))
	}
	stat, statErr := os.Lstat(absolute)
	if statErr != nil {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("No such file or directory: %s", raw),
			"Delete removes a path that exists; there is nothing at that path",
			"confirm the path with Glob or List, then retry Delete with an existing path",
		))
	}
	// 删除符号链接只删链接本身，归属由链接所在目录决定；普通路径需自身在区内。
	container := absolute
	if stat.Mode()&os.ModeSymlink != 0 {
		container = filepath.Dir(absolute)
	}
	if !isWithinWorkspace(container, resolvedRoot) {
		return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("Delete only removes paths inside the workspace: %s", raw),
			"a path outside the workspace cannot be moved to the workspace trash",
			"pass a path inside the workspace, or remove a file elsewhere with Bash",
		))
	}
	relative, relErr := filepath.Rel(resolvedRoot, absolute)
	if relErr == nil {
		first := strings.Split(relative, string(filepath.Separator))[0]
		if first == ".git" {
			return DeletablePath{}, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				"Refusing to delete .git: version history is not recoverable from the trash.",
				"the .git directory holds the repository history",
				"choose a project file or directory inside the workspace instead",
			))
		}
	}
	return DeletablePath{
		Absolute:    absolute,
		IsDirectory: stat.IsDir(),
		IsSymlink:   stat.Mode()&os.ModeSymlink != 0,
	}, nil
}

func trashDestination(absolute string) string {
	relative, err := filepath.Rel(workspaceRoot(), absolute)
	safeRelative := relative
	if err != nil || strings.HasPrefix(relative, "..") {
		safeRelative = filepath.Base(absolute)
	}
	stamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	stamp = strings.NewReplacer(":", "-", ".", "-").Replace(stamp)
	suffix := randomTrashSuffix()
	return filepath.Join(util.GlobalDir(""), "trash", stamp+"-"+suffix, safeRelative)
}

func randomTrashSuffix() string {
	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(raw)
}

func moveToTrash(absolute, destination string) error {
	snapshotBeforeWrite(absolute)
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	if err := os.Rename(absolute, destination); err != nil {
		var linkErr *os.LinkError
		if !(errors.As(err, &linkErr) && errors.Is(linkErr.Err, syscall.EXDEV)) {
			return err
		}
		if copyErr := copyPathRecursive(absolute, destination); copyErr != nil {
			return copyErr
		}
		if rmErr := os.RemoveAll(absolute); rmErr != nil {
			return rmErr
		}
	}
	return nil
}

func copyPathRecursive(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		linkTarget, readErr := os.Readlink(source)
		if readErr != nil {
			return readErr
		}
		return os.Symlink(linkTarget, destination)
	}
	if info.IsDir() {
		if err := os.MkdirAll(destination, info.Mode().Perm()); err != nil {
			return err
		}
		entries, readErr := os.ReadDir(source)
		if readErr != nil {
			return readErr
		}
		for _, entry := range entries {
			if copyErr := copyPathRecursive(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name())); copyErr != nil {
				return copyErr
			}
		}
		return nil
	}
	in, openErr := os.Open(source)
	if openErr != nil {
		return openErr
	}
	defer in.Close()
	out, createErr := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if createErr != nil {
		return createErr
	}
	if _, copyErr := io.Copy(out, in); copyErr != nil {
		out.Close()
		return copyErr
	}
	if closeErr := out.Close(); closeErr != nil {
		return closeErr
	}
	return os.Chtimes(destination, info.ModTime(), info.ModTime())
}

// DeleteFileTool 是 Delete 工具定义。
var DeleteFileTool = &Tool{
	Name:        "Delete",
	DisplayName: "Delete",
	Description: `Delete a file or directory from the workspace. The path is moved into the CLI's trash first, and the result names where it went, so a mistaken deletion can be restored by moving it back. Use Bash's rm only when the workspace trash is explicitly not wanted.
Directories need recursive: true; deleting one without it is refused rather than guessed. The workspace root and .git are never deleted.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath": {Type: "string", Description: "The path to delete"},
			"recursive": {
				Type:        "boolean",
				Description: "Required for a directory; ignored for a file",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		if _, ok := args["filepath"].(string); !ok {
			return PreprocessToolCallResult{}, errors.New(formatToolError(
				"Delete needs a filepath",
				"the path names the file or directory to delete",
				"pass filepath as a string relative to the workspace root",
			))
		}
		filepathText := args["filepath"].(string)
		return PreprocessToolCallResult{
			Args: args,
			Preview: []ToolCallPreview{{
				Type:    "text",
				Content: fmt.Sprintf("Will delete %s (recoverable from the trash)", filepathText),
			}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		target, err := AssertDeletablePath(args["filepath"], "")
		if err != nil {
			return nil, err
		}
		recursive, _ := args["recursive"].(bool)
		if target.IsDirectory && !recursive {
			filepathText, _ := args["filepath"].(string)
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("%s is a directory. Pass recursive: true to delete it.", filepathText),
				"directory deletion is never guessed from a file-shaped call",
				"retry with recursive: true to move the whole directory to the trash, or delete the files inside it one by one",
			))
		}
		destination := trashDestination(target.Absolute)
		if err := moveToTrash(target.Absolute, destination); err != nil {
			return nil, err
		}
		relative, relErr := filepath.Rel(workspaceRoot(), target.Absolute)
		if relErr != nil || relative == "" {
			relative = target.Absolute
		}
		return fmt.Sprintf("Deleted %s. It is recoverable at %s; move it back to restore it.", relative, destination), nil
	},
}
