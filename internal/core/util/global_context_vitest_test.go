// 全局上下文写入测试：整文件写入无残留临时文件；写入中途失败保留旧内容。
// 来源：core/util/GlobalContext.vitest.ts
package util

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func globalContextTemporaryFiles(t *testing.T, filePath string) []string {
	t.Helper()
	dir := filepath.Dir(filePath)
	base := filepath.Base(filePath)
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

func TestGlobalContextFile(t *testing.T) {
	setup := func(t *testing.T) (*GlobalContext, string) {
		t.Helper()
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		filePath := inlineGlobalContextFilePath()
		_ = os.Remove(filePath)
		t.Cleanup(func() { _ = os.Remove(filePath) })
		return &GlobalContext{}, filePath
	}

	t.Run("writes it whole, with no temporary file left behind", func(t *testing.T) {
		ctx, filePath := setup(t)
		if err := ctx.Update("selectedModelsByProfileId", map[string]any{
			"profileA": map[string]any{"chat": "gpt"},
		}); err != nil {
			t.Fatal(err)
		}
		if leftovers := globalContextTemporaryFiles(t, filePath); len(leftovers) != 0 {
			t.Errorf("leftover temp files: %v", leftovers)
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatal(err)
		}
		var written map[string]any
		if err := json.Unmarshal(data, &written); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"profileA": map[string]any{"chat": "gpt"}}
		if !reflect.DeepEqual(written["selectedModelsByProfileId"], want) {
			t.Errorf("written = %#v, want %#v", written["selectedModelsByProfileId"], want)
		}
	})

	t.Run("keeps the previous contents when a write dies partway through", func(t *testing.T) {
		ctx, filePath := setup(t)
		if err := ctx.Update("selectedModelsByProfileId", map[string]any{
			"profileA": map[string]any{"chat": "gpt"},
		}); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatal(err)
		}

		// 临时文件最后 rename 失败，模拟写入中途挂掉。
		original := renameFile
		renameFile = func(oldpath, newpath string) error {
			return errors.New("no space left on device")
		}
		defer func() { renameFile = original }()

		if err := ctx.Update("selectedModelsByProfileId", map[string]any{
			"profileA": map[string]any{"chat": "other"},
		}); err == nil {
			t.Fatal("expected update error")
		}

		after, _ := os.ReadFile(filePath)
		if string(after) != string(before) {
			t.Errorf("file changed: %q != %q", after, before)
		}
		var parsed map[string]any
		if err := json.Unmarshal(before, &parsed); err != nil {
			t.Fatal(err)
		}
		profiles := parsed["selectedModelsByProfileId"].(map[string]any)
		profileA := profiles["profileA"].(map[string]any)
		if profileA["chat"] != "gpt" {
			t.Errorf("chat model = %v, want gpt", profileA["chat"])
		}
	})
}
