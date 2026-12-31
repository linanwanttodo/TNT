// i18n key 一致性检查：源码里字面量引用的 key 必须在字典里定义，
// 中文词条不得引入英文词条没有的占位符（调用方只按英文词条传参）。
package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var placeholderPattern = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

func placeholders(text string) map[string]bool {
	out := map[string]bool{}
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		out[match[1]] = true
	}
	return out
}

func TestPlaceholdersMatchAcrossLocales(t *testing.T) {
	isolateHome(t)
	for i, key := range translationKeys {
		if i >= len(enDictionary) || i >= len(zhDictionary) {
			t.Fatalf("%s: 字典长度不足（keys=%d en=%d zh=%d）", key, len(translationKeys), len(enDictionary), len(zhDictionary))
		}
		inEn := placeholders(enDictionary[i])
		inZh := placeholders(zhDictionary[i])
		// 中文没有单复数形态，允许少掉 {plural}/{line} 这类复数占位符；反过来不行。
		for name := range inZh {
			if !inEn[name] {
				t.Errorf("%s: 中文有占位符 {%s} 英文没有", key, name)
			}
		}
	}
}

// TestLiteralKeysExistInDictionary 扫描 internal/ 与 cmd/ 的 i18n.T("...") 字面量 key。
func TestLiteralKeysExistInDictionary(t *testing.T) {
	isolateHome(t)
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件路径")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	pattern := regexp.MustCompile(`i18n\.T\("([^"]+)"`)
	checked := 0
	for _, dir := range []string{filepath.Join(root, "internal"), filepath.Join(root, "cmd")} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			for _, match := range pattern.FindAllStringSubmatch(string(raw), -1) {
				// 不含点号的字面量是兜底英文句子，T 会原样返回并替换占位符，不是字典 key。
				if !strings.Contains(match[1], ".") {
					continue
				}
				checked++
				if !HasKey(match[1]) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s 使用了未定义的 i18n key %q", rel, match[1])
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("扫描 %s 失败: %v", dir, err)
		}
	}
	if checked < 100 {
		t.Fatalf("只扫描到 %d 处 i18n.T 字面量，扫描路径可能不对", checked)
	}
}
