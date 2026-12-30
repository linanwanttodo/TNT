// 文件用途：把 CLI 侧看似本地的 workspace 路径映射到远端根目录，让现有
// Read/Write/Edit 工具继续按相对路径解析，而字节落在远端主机上。
// 来源：core/ssh/workspaceFileService.ts
package ssh

import (
	"path"
	"path/filepath"
	"strings"
)

// SshWorkspaceFileService 是安装在 tools 工作区文件服务上的远端实现。
// 这里的错误不能静默回退本地文件系统，因此 Authoritative 返回 true。
type SshWorkspaceFileService struct {
	ide        *SshIde
	localRoot  string
	remoteRoot string
}

// NewSshWorkspaceFileService 创建远端工作区文件服务。
func NewSshWorkspaceFileService(ide *SshIde, localRoot, remoteRoot string) *SshWorkspaceFileService {
	return &SshWorkspaceFileService{ide: ide, localRoot: localRoot, remoteRoot: remoteRoot}
}

// Authoritative 报告本服务读写的失败必须上抛，而不是回退本地磁盘。
func (s *SshWorkspaceFileService) Authoritative() bool { return true }

// ToRemotePath 把本地风格路径映射为远端根目录内的路径；越界时返回错误。
func (s *SshWorkspaceFileService) ToRemotePath(absolutePath string) (string, error) {
	localRoot := resolvePath(s.localRoot)
	normalized := resolvePath(absolutePath)
	relative, err := filepath.Rel(localRoot, normalized)
	if err != nil {
		relative = ".."
	}
	if relative == "." {
		relative = ""
	}
	if relative == "" || (!strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative)) {
		posixRelative := filepath.ToSlash(relative)
		target := s.remoteRoot
		if posixRelative != "" {
			target = path.Join(s.remoteRoot, posixRelative)
		}
		return ensureRemotePathWithinRoot(s.remoteRoot, target)
	}
	return ensureRemotePathWithinRoot(s.remoteRoot, filepath.ToSlash(normalized))
}

func (s *SshWorkspaceFileService) ReadTextFile(absolutePath string) (string, error) {
	target, err := s.ToRemotePath(absolutePath)
	if err != nil {
		return "", err
	}
	return s.ide.ReadPath(target)
}

func (s *SshWorkspaceFileService) WriteTextFile(absolutePath, content string) error {
	target, err := s.ToRemotePath(absolutePath)
	if err != nil {
		return err
	}
	return s.ide.WritePath(target, content)
}

func resolvePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}
