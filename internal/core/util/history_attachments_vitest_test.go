// 会话附件外置/回填的 parity 测试。
// 来源：core/util/historyAttachments.vitest.ts
package util

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestHistoryAttachmentsExternalization(t *testing.T) {
	h, global, sessionDir := setupHistoryDir(t)
	attachmentsDir := filepath.Join(global, "attachments")
	t.Setenv("TNT_ATTACHMENTS_DIR", attachmentsDir)

	pngDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("fake-png"))
	cwd, _ := os.Getwd()
	session := map[string]any{
		"sessionId":          "att-session",
		"title":              "Attachments",
		"workspaceDirectory": cwd,
		"history": []any{
			map[string]any{
				"message": map[string]any{
					"role": "user",
					"content": []any{
						map[string]any{"type": "text", "text": "look"},
						map[string]any{"type": "imageUrl", "imageUrl": map[string]any{"url": pngDataURL}},
					},
				},
				"contextItems": []any{},
				"editorState": map[string]any{
					"type": "doc",
					"content": []any{
						map[string]any{"type": "image", "attrs": map[string]any{"src": pngDataURL}},
					},
				},
			},
		},
	}
	snapshot, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}

	after, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(snapshot) {
		t.Fatal("caller's session object was modified by save")
	}

	written, err := os.ReadFile(filepath.Join(sessionDir, "att-session.json"))
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`base64`).Match(written) {
		t.Fatalf("written file should not contain base64: %s", written)
	}
	var parsed map[string]any
	if err := json.Unmarshal(written, &parsed); err != nil {
		t.Fatal(err)
	}
	history := parsed["history"].([]any)
	item := history[0].(map[string]any)
	content := item["message"].(map[string]any)["content"].([]any)
	if content[1].(map[string]any)["type"] != "attachment" {
		t.Fatalf("part type = %v, want attachment", content[1].(map[string]any)["type"])
	}
	editorSrc := item["editorState"].(map[string]any)["content"].([]any)[0].(map[string]any)["attrs"].(map[string]any)["src"].(string)
	if !regexp.MustCompile(`^tnt-attachment://[a-f0-9]{64}$`).MatchString(editorSrc) {
		t.Fatalf("editorState src = %q", editorSrc)
	}

	loaded, err := h.Load("att-session")
	if err != nil {
		t.Fatal(err)
	}
	loadedItem := loaded.History[0]
	loadedEditor := loadedItem.EditorState.(map[string]any)
	loadedSrc := loadedEditor["content"].([]any)[0].(map[string]any)["attrs"].(map[string]any)["src"].(string)
	if loadedSrc != pngDataURL {
		t.Fatalf("rehydrated editor src = %q, want original data URL", loadedSrc)
	}
	loadedContent := loadedItem.Message.Content.([]any)
	if loadedContent[1].(map[string]any)["type"] != "attachment" {
		t.Fatalf("loaded message part type = %v, want attachment", loadedContent[1].(map[string]any)["type"])
	}
}

func TestHistoryAttachmentsStillLoadsLegacyInlineBase64(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	pngDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("fake-png"))
	legacy := map[string]any{
		"sessionId":          "legacy",
		"title":              "Legacy",
		"workspaceDirectory": "",
		"history": []any{
			map[string]any{
				"message": map[string]any{
					"role":    "user",
					"content": []any{map[string]any{"type": "imageUrl", "imageUrl": map[string]any{"url": pngDataURL}}},
				},
				"contextItems": []any{},
			},
		},
	}
	encoded, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(sessionDir, "legacy.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := h.Load("legacy")
	if err != nil {
		t.Fatal(err)
	}
	content := loaded.History[0].Message.Content.([]any)
	urlValue := content[0].(map[string]any)["imageUrl"].(map[string]any)["url"].(string)
	if urlValue != pngDataURL {
		t.Fatalf("legacy url = %q, want %q", urlValue, pngDataURL)
	}
}
