// 守卫：Go 源码里字面量请求的 i18n key 必须在字典里定义。
// 来源：extensions/cli/src/i18n/usedKeysExist.test.ts
package i18n_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

var literalKeyPattern = regexp.MustCompile(`i18n\.T\(\s*"([A-Za-z0-9._-]+)"`)

// 在 Go 源码树里扫描字面量 key；等价于 TS 测试对 src 目录的遍历。
func scanLiteralKeys(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..", "..")
	uses := map[string]string{}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".git" || name == "testdata" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, match := range literalKeyPattern.FindAllStringSubmatch(string(raw), -1) {
			relative, _ := filepath.Rel(root, path)
			uses[match[1]] = filepath.ToSlash(relative)
		}
		return nil
	})
	return uses
}

// 说明：TS 测试用正则查找 t("key")，Go 侧调用统一写成 i18n.T("key", ...)。
var _ = literalKeyPattern

func TestLiteralKeysExistInDictionary(t *testing.T) {
	uses := scanLiteralKeys(t)
	if len(uses) == 0 {
		t.Fatal("scan found no literal translation keys; scanner is broken")
	}
	if i18n.KeyCount() <= 300 {
		t.Fatalf("dictionary key count = %d, want > 300", i18n.KeyCount())
	}
	var unknown []string
	for key, where := range uses {
		if !i18n.HasKey(key) {
			unknown = append(unknown, key+" used in "+where)
		}
	}
	if len(unknown) > 0 {
		t.Fatalf("unknown translation keys: %v", unknown)
	}
}
