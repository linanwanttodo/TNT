// 全局上下文读写测试：布尔/对象值、缺失文件、覆盖、损坏文件保留与只读抢救。
// 来源：core/util/GlobalContextStore.vitest.ts
package util

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func setupGlobalContextEnv(t *testing.T) (*GlobalContext, string) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	filePath := inlineGlobalContextFilePath()
	_ = os.Remove(filePath)
	t.Cleanup(func() { _ = os.Remove(filePath) })
	return &GlobalContext{}, filePath
}

func captureGlobalContextWarn(t *testing.T) *[]string {
	t.Helper()
	var messages []string
	original := globalContextWarn
	globalContextWarn = func(message string) { messages = append(messages, message) }
	t.Cleanup(func() { globalContextWarn = original })
	return &messages
}

func TestGlobalContextStore(t *testing.T) {
	t.Run("should update and get a boolean value correctly", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("indexingPaused", true); err != nil {
			t.Fatal(err)
		}
		value, ok := ctx.Get("indexingPaused")
		if !ok || value != true {
			t.Errorf("Get = %v, %v; want true", value, ok)
		}
	})

	t.Run("should update and get an object value correctly", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("lastSelectedProfileForWorkspace", map[string]any{"workspace-1": "profile-1"}); err != nil {
			t.Fatal(err)
		}
		value, ok := ctx.Get("lastSelectedProfileForWorkspace")
		if !ok || !reflect.DeepEqual(value, map[string]any{"workspace-1": "profile-1"}) {
			t.Errorf("Get = %#v, %v", value, ok)
		}
	})

	t.Run("should handle non-existent global context file gracefully on get", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if value, ok := ctx.Get("indexingPaused"); ok || value != nil {
			t.Errorf("Get = %v, %v; want nil, false", value, ok)
		}
	})

	t.Run("should handle non-existent global context file gracefully on update", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("indexingPaused", true); err != nil {
			t.Fatal(err)
		}
		if value, ok := ctx.Get("indexingPaused"); !ok || value != true {
			t.Errorf("Get = %v, %v; want true", value, ok)
		}
	})

	t.Run("should overwrite existing values", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("indexingPaused", true); err != nil {
			t.Fatal(err)
		}
		if value, _ := ctx.Get("indexingPaused"); value != true {
			t.Errorf("first get = %v, want true", value)
		}
		if err := ctx.Update("indexingPaused", false); err != nil {
			t.Fatal(err)
		}
		if value, _ := ctx.Get("indexingPaused"); value != false {
			t.Errorf("second get = %v, want false", value)
		}
	})

	t.Run("should handle JSON parsing errors gracefully on get", func(t *testing.T) {
		ctx, filePath := setupGlobalContextEnv(t)
		warnings := captureGlobalContextWarn(t)
		if err := os.WriteFile(filePath, []byte("{ invalid json }"), 0o644); err != nil {
			t.Fatal(err)
		}
		value, ok := ctx.Get("indexingPaused")
		if ok || value != nil {
			t.Errorf("Get = %v, %v; want nil, false", value, ok)
		}
		if len(*warnings) != 1 || !strings.Contains((*warnings)[0], "file preserved, not deleted") {
			t.Errorf("warnings = %v, want file preserved message", *warnings)
		}
	})

	t.Run("preserves corrupted file on get (never deletes user state)", func(t *testing.T) {
		ctx, filePath := setupGlobalContextEnv(t)
		captureGlobalContextWarn(t)
		if err := os.WriteFile(filePath, []byte("{ invalid json }"), 0o644); err != nil {
			t.Fatal(err)
		}
		if value, ok := ctx.Get("indexingPaused"); ok || value != nil {
			t.Errorf("Get = %v, %v; want nil, false", value, ok)
		}
		content, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("corrupted file must be preserved: %v", err)
		}
		if string(content) != "{ invalid json }" {
			t.Errorf("file content = %q, want unchanged", content)
		}
	})

	t.Run("refuses to overwrite corrupted file on update and throws", func(t *testing.T) {
		ctx, filePath := setupGlobalContextEnv(t)
		if err := os.WriteFile(filePath, []byte("{ invalid json }"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := ctx.Update("indexingPaused", true)
		if err == nil || !strings.Contains(err.Error(), "Refusing to overwrite malformed") {
			t.Errorf("update error = %v, want refusal", err)
		}
		content, _ := os.ReadFile(filePath)
		if string(content) != "{ invalid json }" {
			t.Errorf("file content = %q, want unchanged", content)
		}
	})

	t.Run("should update and retrieve multiple values correctly", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("indexingPaused", true); err != nil {
			t.Fatal(err)
		}
		if err := ctx.Update("showConfigUpdateToast", false); err != nil {
			t.Fatal(err)
		}
		if value, _ := ctx.Get("indexingPaused"); value != true {
			t.Errorf("indexingPaused = %v, want true", value)
		}
		if value, _ := ctx.Get("showConfigUpdateToast"); value != false {
			t.Errorf("showConfigUpdateToast = %v, want false", value)
		}
	})

	t.Run("should handle updating hasAlreadyCreatedAPromptFile correctly", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if err := ctx.Update("hasAlreadyCreatedAPromptFile", true); err != nil {
			t.Fatal(err)
		}
		if value, _ := ctx.Get("hasAlreadyCreatedAPromptFile"); value != true {
			t.Errorf("value = %v, want true", value)
		}
	})

	t.Run("should not crash or throw when getting a key that hasn't been set", func(t *testing.T) {
		ctx, _ := setupGlobalContextEnv(t)
		if value, ok := ctx.Get("hasAlreadyCreatedAPromptFile"); ok || value != nil {
			t.Errorf("Get = %v, %v; want nil, false", value, ok)
		}
	})

	t.Run("salvage functionality (read-only)", func(t *testing.T) {
		corruptedWithSharedConfig := func(sharedConfig string) string {
			return "{\n  \"indexingPaused\": true,\n  \"sharedConfig\": " + sharedConfig + ",\n  \"corrupted\": { invalid json\n}\n"
		}

		t.Run("salvages allowAnonymousTelemetry on read without touching the file", func(t *testing.T) {
			ctx, filePath := setupGlobalContextEnv(t)
			captureGlobalContextWarn(t)
			content := corruptedWithSharedConfig(`{"allowAnonymousTelemetry": false}`)
			if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			value, ok := ctx.Get("sharedConfig")
			if !ok || !reflect.DeepEqual(value, map[string]any{"allowAnonymousTelemetry": false}) {
				t.Errorf("Get = %#v, %v", value, ok)
			}
			if got, exists := ctx.GetSharedConfig()["allowAnonymousTelemetry"]; !exists || got != false {
				t.Errorf("sharedConfig allowAnonymousTelemetry = %v, want false", got)
			}
			after, _ := os.ReadFile(filePath)
			if string(after) != content {
				t.Error("file must not be modified by read")
			}
		})

		t.Run("update on corrupted file throws even when salvage is possible", func(t *testing.T) {
			ctx, filePath := setupGlobalContextEnv(t)
			content := corruptedWithSharedConfig(`{"allowAnonymousTelemetry": false}`)
			if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			err := ctx.Update("indexingPaused", false)
			if err == nil || !strings.Contains(err.Error(), "Refusing to overwrite malformed") {
				t.Errorf("update error = %v, want refusal", err)
			}
			after, _ := os.ReadFile(filePath)
			if string(after) != content {
				t.Error("file must not change on refused update")
			}
		})

		t.Run("does not salvage an invalid allowAnonymousTelemetry", func(t *testing.T) {
			ctx, filePath := setupGlobalContextEnv(t)
			captureGlobalContextWarn(t)
			content := corruptedWithSharedConfig(`{"allowAnonymousTelemetry": "not-a-boolean"}`)
			if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if value, ok := ctx.Get("sharedConfig"); ok || value != nil {
				t.Errorf("Get = %#v, %v; want nil, false", value, ok)
			}
		})

		t.Run("completely unparseable content: get undefined, update throws, file kept", func(t *testing.T) {
			ctx, filePath := setupGlobalContextEnv(t)
			captureGlobalContextWarn(t)
			garbage := "complete garbage not json at all"
			if err := os.WriteFile(filePath, []byte(garbage), 0o644); err != nil {
				t.Fatal(err)
			}
			if value, ok := ctx.Get("indexingPaused"); ok || value != nil {
				t.Errorf("Get = %#v, %v; want nil, false", value, ok)
			}
			err := ctx.Update("indexingPaused", true)
			if err == nil || !strings.Contains(err.Error(), "Refusing to overwrite malformed") {
				t.Errorf("update error = %v, want refusal", err)
			}
			after, _ := os.ReadFile(filePath)
			if string(after) != garbage {
				t.Errorf("file content = %q, want unchanged", after)
			}
		})
	})
}
