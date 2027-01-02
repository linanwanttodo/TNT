// 追加式日志的轮转写入：单文件超过上限后把旧文件依次改成 .1、.2……，丢弃最旧的一份。
// 日志与遥测这类只追加的证据文件用它兜底，避免长期运行把磁盘写满。
package util

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var rotatingFileMu sync.Mutex

// AppendRotatingFile 追加 data 到 path；文件超过 maxBytes 时先轮转，最多保留
// maxFiles 个文件（活动文件加上 maxFiles-1 个轮转兄弟）。
func AppendRotatingFile(path string, data []byte, maxBytes int64, maxFiles int, mode os.FileMode) error {
	if maxFiles < 1 {
		maxFiles = 1
	}
	if mode == 0 {
		mode = 0o600
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	rotatingFileMu.Lock()
	defer rotatingFileMu.Unlock()
	if info, err := os.Stat(path); err == nil && info.Size() > 0 && info.Size()+int64(len(data)) > maxBytes {
		RotateSiblingFiles(path, maxFiles)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// RotateSiblingFiles 把 path 轮换为 path.1，旧兄弟顺延，超出 maxFiles 的最旧文件被删除。
func RotateSiblingFiles(path string, maxFiles int) {
	if maxFiles <= 1 {
		_ = os.Remove(path)
		return
	}
	_ = os.Remove(fmt.Sprintf("%s.%d", path, maxFiles-1))
	for i := maxFiles - 2; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", path, i), fmt.Sprintf("%s.%d", path, i+1))
	}
	_ = os.Rename(path, path+".1")
}
