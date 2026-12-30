// 文件原子写入：临时文件 + rename，让读者只看到旧内容或新内容。
// 用于会话、全局上下文、配置文件和编辑工具等一旦被截断就无法恢复的文件。
//
// 来源：core/util/atomicWrite.ts
package util

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
)

// renameFile 是 os.Rename 的测试缝，用例替换它来模拟最后一步失败。
var renameFile = os.Rename

// WriteFileAtomically 一步写入文件；写入经临时兄弟文件完成并 rename 到目标。
// 目标必须是真实路径：rename 到符号链接会替换链接本身，所以要跟随链接；
// 同时把原文件权限带到新文件，避免 0600 被默认权限悄悄放宽。
func WriteFileAtomically(filePath, contents string) error {
	absolutePath, err := filepath.Abs(filePath)
	if err != nil {
		absolutePath = filePath
	}
	realPath := resolveToRealPath(absolutePath)
	temporaryPath := realPath + "." + randomHexID() + ".tmp"

	var mode os.FileMode
	hasMode := false
	if info, statErr := os.Stat(realPath); statErr == nil {
		mode = info.Mode().Perm()
		hasMode = true
	}

	err = func() error {
		perm := os.FileMode(0o666)
		if hasMode {
			perm = mode
		}
		if writeErr := os.WriteFile(temporaryPath, []byte(contents), perm); writeErr != nil {
			return writeErr
		}
		if hasMode {
			// 有些文件系统拒绝 chmod；创建时已用接近的模式，不能因此让写入失败。
			_ = os.Chmod(temporaryPath, mode)
		}
		return renameFile(temporaryPath, realPath)
	}()
	if err != nil {
		_ = os.Remove(temporaryPath)
		return err
	}
	return nil
}

// resolveToRealPath 解析目标的真实路径；文件还不存在时解析父目录，
// 这样通过符号链接目录写入仍落在真实位置。
func resolveToRealPath(filePath string) string {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		return resolved
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(filePath)); err == nil {
		return filepath.Join(dir, filepath.Base(filePath))
	}
	return filePath
}

func randomHexID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
