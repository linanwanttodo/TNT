// config.yaml 原子写入测试：整文件写入且不遗留临时文件，写入失败时旧配置保持不变。
//
// 来源：extensions/cli/src/config/writeConfigAtomic.test.ts
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func leftoverTemporaryFiles(configPath string) []string {
	dir := filepath.Dir(configPath)
	base := filepath.Base(configPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var leftovers []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, base+".") && strings.HasSuffix(name, ".tmp") {
			leftovers = append(leftovers, name)
		}
	}
	return leftovers
}

func TestWriteConfigAtomic(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	configPath := ConfigPath()

	t.Run("writes it whole, with no temporary file left behind", func(t *testing.T) {
		if err := WriteConfig("name: first\n"); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != "name: first\n" {
			t.Fatalf("unexpected contents: %q", string(raw))
		}
		if leftovers := leftoverTemporaryFiles(configPath); len(leftovers) != 0 {
			t.Fatalf("temporary files left behind: %v", leftovers)
		}
	})

	t.Run("keeps the previous config when a write dies partway through", func(t *testing.T) {
		if err := WriteConfig("name: first\n"); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		previous := writeFileAtomicallyFunc
		writeFileAtomicallyFunc = func(path, contents string) error {
			return errors.New("no space left on device")
		}
		defer func() { writeFileAtomicallyFunc = previous }()

		if err := WriteConfig("name: second\n"); err == nil {
			t.Fatal("expected write failure")
		}
		after, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatalf("previous config changed: %q", string(after))
		}
		if leftovers := leftoverTemporaryFiles(configPath); len(leftovers) != 0 {
			t.Fatalf("temporary files left behind: %v", leftovers)
		}
	})
}
