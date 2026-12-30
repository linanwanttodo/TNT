// Package test 提供共享测试夹具：隔离工作目录、全局 TNT 目录与 vi-test 等价的环境初始化。
// 来源：core/test/testDir.ts
package test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// TestDirPath 返回测试工作目录的本地路径，放在系统临时目录下以免污染仓库。
var TestDirPath = filepath.Join(os.TempDir(), "testWorkspaceDir")

// TestDirURI 返回测试工作目录的 file:// URI。
var TestDirURI = localPathToURI(TestDirPath)

func localPathToURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
}

func localPathOrURI(pathOrURI string) string {
	if !strings.HasPrefix(pathOrURI, "file://") {
		return pathOrURI
	}
	parsed, err := url.Parse(pathOrURI)
	if err != nil {
		return pathOrURI
	}
	if decoded, err := url.PathUnescape(parsed.Path); err == nil {
		return filepath.FromSlash(decoded)
	}
	return filepath.FromSlash(parsed.Path)
}

// TestDirEntry 描述要写入测试目录的条目：Path 以 "/" 结尾的建目录，
// HasContents 为 true 的写文件内容，否则建空文件（等价于 TS 的 string | [string, string]）。
type TestDirEntry struct {
	Path        string
	Contents    string
	HasContents bool
}

// Entry 创建一个空文件/目录条目（"index/" 建目录，"file.ts" 建空文件）。
func Entry(path string) TestDirEntry {
	return TestDirEntry{Path: path}
}

// FileEntry 创建带内容的文件条目。
func FileEntry(path, contents string) TestDirEntry {
	return TestDirEntry{Path: path, Contents: contents, HasContents: true}
}

// SetUpTestDir 重建空的测试工作目录。
func SetUpTestDir() error {
	if _, err := os.Stat(TestDirPath); err == nil {
		if err := os.RemoveAll(TestDirPath); err != nil {
			return err
		}
	}
	return os.MkdirAll(TestDirPath, 0o755)
}

// TearDownTestDir 删除测试工作目录。
func TearDownTestDir() {
	_ = os.RemoveAll(TestDirPath)
}

// AddToTestDir 按条目清单往测试工作目录里建目录或文件；条目可传本地路径或 file URI。
func AddToTestDir(entries ...TestDirEntry) error {
	for _, entry := range entries {
		local := localPathOrURI(entry.Path)
		filepathTarget := filepath.Join(TestDirPath, local)
		if err := os.MkdirAll(filepath.Dir(filepathTarget), 0o755); err != nil {
			return err
		}
		switch {
		case entry.HasContents:
			if err := os.WriteFile(filepathTarget, []byte(entry.Contents), 0o644); err != nil {
				return err
			}
		case strings.HasSuffix(local, "/"):
			if err := os.MkdirAll(filepathTarget, 0o755); err != nil {
				return err
			}
		default:
			if err := os.WriteFile(filepathTarget, nil, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
