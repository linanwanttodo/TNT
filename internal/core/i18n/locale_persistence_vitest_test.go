// locale 持久化测试：settings.json 整文件写入、丢弃旧 locale 键、失败不破坏旧文件。
// 来源：core/i18n/localePersistence.vitest.ts
package i18n

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func settingsFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(util.GlobalDir(""), "settings.json")
}

func leftoverTempFiles(t *testing.T) []string {
	t.Helper()
	dir := filepath.Dir(settingsFile(t))
	base := filepath.Base(settingsFile(t))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, base+".") && strings.HasSuffix(name, ".tmp") {
			found = append(found, name)
		}
	}
	return found
}

func otherLocale() Locale {
	if GetLocale() == LocaleEn {
		return LocaleZhCN
	}
	return LocaleEn
}

func TestWritesLocaleWholeAndKeepsOtherSettings(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	SetLocale(LocaleEn)
	if err := os.MkdirAll(filepath.Dir(settingsFile(t)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsFile(t), []byte(`{"theme":"dark","locale":"en"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	SetLocale(otherLocale())

	raw, err := os.ReadFile(settingsFile(t))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"language": "`+string(GetLocale())+`"`) {
		t.Errorf("settings = %s, want language = current locale", text)
	}
	if strings.Contains(text, `"locale"`) {
		t.Errorf("settings = %s, want legacy locale key dropped", text)
	}
	if !strings.Contains(text, `"theme": "dark"`) {
		t.Errorf("settings = %s, want theme kept", text)
	}
	if left := leftoverTempFiles(t); len(left) != 0 {
		t.Errorf("leftover temp files: %v", left)
	}
}

func TestKeepsPreviousSettingsWhenWriteFails(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	SetLocale(LocaleEn)
	if err := os.MkdirAll(filepath.Dir(settingsFile(t)), 0o755); err != nil {
		t.Fatal(err)
	}
	before := `{"theme":"dark"}`
	if err := os.WriteFile(settingsFile(t), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	// 模拟写到一半失败：临时文件无法创建，目标文件必须保持原样。
	// shortcut: 非 root 环境用只读目录模拟；root 下跳过该断言。
	dir := filepath.Dir(settingsFile(t))
	// Windows 没有 POSIX 目录权限，只读目录仍可写入，跳过该断言。
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o755)
		SetLocale(otherLocale())
		raw, err := os.ReadFile(settingsFile(t))
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != before {
			t.Errorf("settings = %q, want unchanged %q", raw, before)
		}
	}
}
