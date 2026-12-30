// 文件用途：工作区文件读写服务：优先走 ACP 编辑器提供的未保存缓冲区，失败时回退本地磁盘；
// 写入经符号链接解析后必须仍落在工作区内，防止通过链接改到工作区外的文件。
//
// 来源：core/tools/workspaceFiles.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// WorkspaceFileService 是 ACP 编辑器拥有的文件操作接口。
// 安装后读取看到编辑器未保存的缓冲，写入更新缓冲而不是磁盘上的旧副本。
type WorkspaceFileService interface {
	ReadTextFile(absolutePath string) (string, error)
	WriteTextFile(absolutePath string, content string) error
}

// authoritativeWorkspaceFileService 是可选的 authoritative 标记：
// 为 true 时失败直接上抛，不静默回退本地磁盘。
type authoritativeWorkspaceFileService interface {
	Authoritative() bool
}

func isAuthoritative(service WorkspaceFileService) bool {
	if marked, ok := service.(authoritativeWorkspaceFileService); ok {
		return marked.Authoritative()
	}
	return false
}

var (
	workspaceFileServiceMu sync.RWMutex
	activeFileService      WorkspaceFileService
)

// SetWorkspaceFileService 安装或卸载当前工作区文件服务。
func SetWorkspaceFileService(service WorkspaceFileService) {
	workspaceFileServiceMu.Lock()
	defer workspaceFileServiceMu.Unlock()
	activeFileService = service
}

// IsWorkspaceFileServiceActive 报告当前是否安装了工作区文件服务。
func IsWorkspaceFileServiceActive() bool {
	workspaceFileServiceMu.RLock()
	defer workspaceFileServiceMu.RUnlock()
	return activeFileService != nil
}

func currentWorkspaceFileService() WorkspaceFileService {
	workspaceFileServiceMu.RLock()
	defer workspaceFileServiceMu.RUnlock()
	return activeFileService
}

// WorkspaceRead 是工作区文件读取结果；Client 表示内容来自编辑器缓冲。
type WorkspaceRead struct {
	Content  string
	RealPath string
	Client   bool
}

// ReadWorkspaceTextFile 读取工作区内的文本文件。
func ReadWorkspaceTextFile(ctx context.Context, filePath string) (WorkspaceRead, error) {
	root := util.WorkspaceRoot(ctx)
	absolute := resolveWorkspacePath(root, filePath)
	if active := currentWorkspaceFileService(); active != nil {
		content, err := active.ReadTextFile(absolute)
		if err == nil {
			return WorkspaceRead{Content: content, RealPath: absolute, Client: true}, nil
		}
		// 编辑器可能未打开该文件或拒绝读取；本地存在时仍可读磁盘上的保存副本。
		if isAuthoritative(active) {
			return WorkspaceRead{}, err
		}
	}

	if _, err := os.Stat(absolute); err != nil {
		if os.IsNotExist(err) {
			return WorkspaceRead{}, fmt.Errorf("File does not exist: %s", filePath)
		}
		return WorkspaceRead{}, err
	}
	realPath := absolute
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		realPath = resolved
	}
	data, err := os.ReadFile(realPath)
	if err != nil {
		return WorkspaceRead{}, err
	}
	return WorkspaceRead{Content: string(data), RealPath: realPath, Client: false}, nil
}

// ReadWorkspaceTextFileIfExists 读取工作区文本文件，不存在或读取失败返回 nil。
func ReadWorkspaceTextFileIfExists(ctx context.Context, filePath string) *WorkspaceRead {
	read, err := ReadWorkspaceTextFile(ctx, filePath)
	if err != nil {
		return nil
	}
	return &read
}

// WorkspaceWriteOptions 是工作区写入选项。
type WorkspaceWriteOptions struct {
	CreateParent bool
}

// WorkspaceWrite 是工作区写入结果。
type WorkspaceWrite struct {
	RealPath string
	Client   bool
}

func resolveWorkspacePath(root, filePath string) string {
	if filepath.IsAbs(filePath) {
		return filepath.Clean(filePath)
	}
	return filepath.Clean(filepath.Join(root, filePath))
}

// isOutside 判断相对路径是否离开根目录。
// path.relative 对父级返回 ".." 和 "../x"，而 "..env" 这样的同级文件名仍在工作区内。
func isOutside(relative string) bool {
	return relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) ||
		isAbs(relative)
}

func isAbs(relative string) bool {
	return filepath.IsAbs(relative) || strings.HasPrefix(relative, "/")
}

// assertWriteStaysInWorkspace 拒绝经由符号链接逃出工作区的写入。
func assertWriteStaysInWorkspace(ctx context.Context, absolute string) error {
	lexicalRoot := resolveWorkspacePath(util.WorkspaceRoot(ctx), ".")
	lexicalRelative, err := filepath.Rel(lexicalRoot, absolute)
	if err != nil {
		return nil
	}
	// 调用方显式给出工作区外的绝对路径是其选择；这里只拒绝看似本地却解析到别处的路径。
	if isOutside(lexicalRelative) {
		return nil
	}
	root, err := filepath.EvalSymlinks(lexicalRoot)
	if err != nil {
		return nil
	}
	target, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr != nil {
			return nil
		}
		target = filepath.Join(parent, filepath.Base(absolute))
	}
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return nil
	}
	if isOutside(relative) {
		return errors.New(fmt.Sprintf("Refusing to write %s: it resolves outside the workspace through a symlink.", absolute))
	}
	return nil
}

// WriteWorkspaceTextFile 写入工作区内的文本文件。
func WriteWorkspaceTextFile(ctx context.Context, filePath, content string, options *WorkspaceWriteOptions) (WorkspaceWrite, error) {
	root := util.WorkspaceRoot(ctx)
	absolute := resolveWorkspacePath(root, filePath)
	if active := currentWorkspaceFileService(); active != nil {
		err := active.WriteTextFile(absolute, content)
		if err == nil {
			return WorkspaceWrite{RealPath: absolute, Client: true}, nil
		}
		// 编辑器请求失败时不能悄悄丢掉修改，回退本地写入。
		if isAuthoritative(active) {
			return WorkspaceWrite{}, err
		}
	}

	if options != nil && options.CreateParent {
		if err := os.MkdirAll(filepath.Dir(absolute), 0o777); err != nil {
			return WorkspaceWrite{}, err
		}
	}
	if err := assertWriteStaysInWorkspace(ctx, absolute); err != nil {
		return WorkspaceWrite{}, err
	}
	if err := util.WriteFileAtomically(absolute, content); err != nil {
		return WorkspaceWrite{}, err
	}
	return WorkspaceWrite{RealPath: absolute, Client: false}, nil
}
