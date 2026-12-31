// 附件物化/外置/还原测试（对应 core/attachments/materialize.vitest.ts）。
//
// 来源：core/attachments/materialize.vitest.ts
package attachments

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func setupMaterializeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	t.Setenv("TNT_ATTACHMENTS_DIR", root)
	return root
}

var testPNG = []byte("fake-png")

func pngDataURL() string {
	return "data:image/png;base64," + encodeBase64(testPNG)
}

func historyWithImage() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{
			Message: core.ChatMessage{
				Role: "user",
				Content: []core.MessagePart{
					{Type: "text", Text: "look"},
					{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: pngDataURL()}},
				},
			},
			ContextItems: []core.ContextItemWithID{},
			EditorState: map[string]any{
				"type": "doc",
				"content": []any{
					map[string]any{
						"type": "paragraph",
						"content": []any{
							map[string]any{"type": "text", "text": "look "},
							map[string]any{"type": "image", "attrs": map[string]any{"src": pngDataURL(), "alt": "shot"}},
						},
					},
				},
			},
		},
	}
}

func TestShouldInlineImages(t *testing.T) {
	cases := []struct {
		name          string
		tools         []any
		supportsImage bool
		want          bool
	}{
		{"undefined tools", nil, true, true},
		{"empty tools", []any{}, true, true},
		{"unrelated tool", []any{map[string]any{"function": map[string]any{"name": "Write"}}}, true, true},
		{"Read function tool", []any{map[string]any{"function": map[string]any{"name": "Read"}}}, true, false},
		{"read_file named tool", []any{map[string]any{"name": "read_file"}}, true, false},
		{"no image support", nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldInlineImages(tc.tools, tc.supportsImage); got != tc.want {
				t.Fatalf("ShouldInlineImages = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMaterializeMessagesNoAttachmentsReturnsSameSlice(t *testing.T) {
	messages := []core.ChatMessage{{Role: "user", Content: "hi"}}
	result := MaterializeMessages(messages, nil)
	if len(result) != 1 || &result[0] != &messages[0] {
		t.Fatal("expected same slice back when there are no attachments")
	}
}

func TestMaterializeMessagesReferencesImageByPathByDefault(t *testing.T) {
	root := setupMaterializeRoot(t)
	ref := mustPut(t, testPNG, PutAttachmentOptions{Mime: "image/png", Name: "shot.png"})
	messages := []core.ChatMessage{{
		Role: "user",
		Content: []core.MessagePart{
			{Type: "text", Text: "look"},
			{Type: "attachment", Attachment: &ref},
		},
	}}
	result := MaterializeMessages(messages, nil)
	parts, ok := result[0].Content.([]core.MessagePart)
	if !ok {
		t.Fatalf("content type = %T", result[0].Content)
	}
	if parts[0].Type != "text" || parts[0].Text != "look" {
		t.Fatalf("parts[0] = %+v", parts[0])
	}
	if parts[1].Type != "text" {
		t.Fatalf("parts[1].Type = %q", parts[1].Type)
	}
	prefix := "^\\[Image: " + regexp.QuoteMeta(root) + `[/\\]`
	if !regexp.MustCompile(prefix).MatchString(parts[1].Text) {
		t.Fatalf("parts[1].Text = %q", parts[1].Text)
	}
	if !strings.Contains(parts[1].Text, ref.Ref+".png]") {
		t.Fatalf("parts[1].Text = %q, want hash suffix", parts[1].Text)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "base64") {
		t.Fatal("materialized message must not contain base64")
	}
}

func TestMaterializeMessagesInlinesWhenRequested(t *testing.T) {
	setupMaterializeRoot(t)
	ref := mustPut(t, testPNG, PutAttachmentOptions{Mime: "image/png", Name: "shot.png"})
	result := MaterializeMessages([]core.ChatMessage{{
		Role:    "user",
		Content: []core.MessagePart{{Type: "attachment", Attachment: &ref}},
	}}, &MaterializeOptions{InlineImages: true})
	parts := result[0].Content.([]core.MessagePart)
	if len(parts) != 1 || parts[0].Type != "imageUrl" || parts[0].ImageURL.URL != pngDataURL() {
		t.Fatalf("parts = %+v", parts)
	}
}

func TestMaterializeMessagesAutoInlinesOver3MB(t *testing.T) {
	setupMaterializeRoot(t)
	big := bytes.Repeat([]byte{7}, 3*1024*1024+1)
	ref := mustPut(t, big, PutAttachmentOptions{Mime: "image/png", Name: "big.png"})
	result := MaterializeMessages([]core.ChatMessage{{
		Role:    "user",
		Content: []core.MessagePart{{Type: "attachment", Attachment: &ref}},
	}}, nil)
	parts := result[0].Content.([]core.MessagePart)
	if parts[0].Type != "imageUrl" {
		t.Fatalf("type = %q, want imageUrl", parts[0].Type)
	}
	if !strings.HasPrefix(parts[0].ImageURL.URL, "data:image/png;base64,") {
		t.Fatal("expected data URL")
	}
}

func TestMaterializeMessagesFileAttachmentPathRef(t *testing.T) {
	root := setupMaterializeRoot(t)
	filePath := filepath.Join(root, "report.pdf")
	if err := os.WriteFile(filePath, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	// 实现会解析符号链接/Windows 短路径，fixture 也取真实路径比较。
	if real, err := filepath.EvalSymlinks(filePath); err == nil {
		filePath = real
	}
	ref, err := AttachmentRefForPath(filePath)
	if err != nil {
		t.Fatal(err)
	}
	result := MaterializeMessages([]core.ChatMessage{{
		Role:    "user",
		Content: []core.MessagePart{{Type: "attachment", Attachment: &ref}},
	}}, nil)
	parts := result[0].Content.([]core.MessagePart)
	want := "[File: " + filePath + "]"
	if len(parts) != 1 || parts[0].Type != "text" || parts[0].Text != want {
		t.Fatalf("content = %+v, want %q", parts, want)
	}
}

func TestMaterializeMessagesDegradesMissingAttachments(t *testing.T) {
	root := setupMaterializeRoot(t)
	result := MaterializeMessages([]core.ChatMessage{{
		Role: "user",
		Content: []core.MessagePart{
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "image", Ref: strings.Repeat("e", 64), Mime: "image/png", Size: 10, Name: "gone.png"}},
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "file", Path: filepath.Join(root, "gone.txt"), Mime: "text/plain", Size: 10, Name: "gone.txt"}},
		},
	}}, nil)
	parts := result[0].Content.([]core.MessagePart)
	if parts[0].Text != "[Image attachment unavailable: gone.png]" {
		t.Fatalf("parts[0] = %q", parts[0].Text)
	}
	if parts[1].Text != "[File attachment unavailable: gone.txt]" {
		t.Fatalf("parts[1] = %q", parts[1].Text)
	}

	inline := MaterializeMessages([]core.ChatMessage{{
		Role: "user",
		Content: []core.MessagePart{
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "image", Ref: strings.Repeat("e", 64), Mime: "image/png", Size: 10, Name: "gone.png"}},
		},
	}}, &MaterializeOptions{InlineImages: true})
	inlineParts := inline[0].Content.([]core.MessagePart)
	if inlineParts[0].Text != "[Image attachment unavailable: gone.png]" {
		t.Fatalf("inline parts[0] = %q", inlineParts[0].Text)
	}
}

func TestExternalizeAndRehydrate(t *testing.T) {
	setupMaterializeRoot(t)
	history := historyWithImage()
	snapshot, _ := json.Marshal(history)

	externalized := ExternalizeHistoryAttachments(history)
	after, _ := json.Marshal(history)
	if string(after) != string(snapshot) {
		t.Fatal("input history must not be mutated")
	}
	parts := externalized[0].Message.Content.([]core.MessagePart)
	if parts[0].Type != "text" || parts[0].Text != "look" {
		t.Fatalf("parts[0] = %+v", parts[0])
	}
	if parts[1].Type != "attachment" || parts[1].Attachment == nil || parts[1].Attachment.Kind != "image" {
		t.Fatalf("parts[1] = %+v", parts[1])
	}
	if !attachmentHashPattern.MatchString(parts[1].Attachment.Ref) {
		t.Fatalf("ref = %q", parts[1].Attachment.Ref)
	}
	raw, _ := json.Marshal(externalized)
	if strings.Contains(string(raw), "base64") {
		t.Fatal("externalized history must not contain base64")
	}
	editorSrc := externalizedEditorImageSrc(t, externalized)
	if editorSrc != AttachmentURI(parts[1].Attachment.Ref) {
		t.Fatalf("editor src = %q", editorSrc)
	}

	rehydrated := RehydrateEditorStateAttachments(externalized)
	if got := rehydratedEditorImageSrc(t, rehydrated); got != pngDataURL() {
		t.Fatalf("rehydrated src = %q, want data URL", got)
	}
	rehydratedParts := rehydrated[0].Message.Content.([]core.MessagePart)
	if rehydratedParts[1].Type != "attachment" {
		t.Fatalf("message content should stay a reference, got %q", rehydratedParts[1].Type)
	}
	if !strings.HasPrefix(externalizedEditorImageSrc(t, externalized), "tnt-attachment://") {
		t.Fatal("input not mutated during rehydrate")
	}
}

func externalizedEditorImageSrc(t *testing.T, history []core.ChatHistoryItem) string {
	t.Helper()
	state := history[0].EditorState.(map[string]any)
	content := state["content"].([]any)
	paragraph := content[0].(map[string]any)
	children := paragraph["content"].([]any)
	image := children[1].(map[string]any)
	attrs := image["attrs"].(map[string]any)
	return attrs["src"].(string)
}

func rehydratedEditorImageSrc(t *testing.T, history []core.ChatHistoryItem) string {
	t.Helper()
	state := history[0].EditorState.(map[string]any)
	content := state["content"].([]any)
	if first, ok := content[0].(map[string]any); ok {
		if attrs, ok := first["attrs"].(map[string]any); ok {
			if src, ok := attrs["src"].(string); ok {
				return src
			}
		}
		if children, ok := first["content"].([]any); ok && len(children) > 1 {
			if image, ok := children[1].(map[string]any); ok {
				if attrs, ok := image["attrs"].(map[string]any); ok {
					if src, ok := attrs["src"].(string); ok {
						return src
					}
				}
			}
		}
	}
	t.Fatal("editor image src not found")
	return ""
}

func TestRehydrateKeepsURITWhenStoredFileMissing(t *testing.T) {
	setupMaterializeRoot(t)
	uri := AttachmentURI(strings.Repeat("f", 64))
	history := []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: "hi"},
		ContextItems: []core.ContextItemWithID{},
		EditorState: map[string]any{
			"type": "doc",
			"content": []any{
				map[string]any{"type": "image", "attrs": map[string]any{"src": uri}},
			},
		},
	}}
	rehydrated := RehydrateEditorStateAttachments(history)
	src := rehydratedEditorImageSrc(t, rehydrated)
	if src != uri {
		t.Fatalf("src = %q, want %q", src, uri)
	}
}

func TestExternalizeLeavesNonDataImageUrlsAlone(t *testing.T) {
	setupMaterializeRoot(t)
	history := []core.ChatHistoryItem{{
		Message: core.ChatMessage{
			Role: "user",
			Content: []core.MessagePart{
				{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "https://example.com/a.png"}},
			},
		},
		ContextItems: []core.ContextItemWithID{},
	}}
	want, _ := json.Marshal(history)
	got, _ := json.Marshal(ExternalizeHistoryAttachments(history))
	if string(got) != string(want) {
		t.Fatalf("externalize = %s, want %s", got, want)
	}
}

func TestWithoutBackendRendersPathAndPlaceholders(t *testing.T) {
	setupMaterializeRoot(t)
	SetAttachmentStoreBackend(nil)
	defer RegisterAttachmentStoreBackend()

	result := MaterializeMessages([]core.ChatMessage{{
		Role: "user",
		Content: []core.MessagePart{
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "image", Path: "/tmp/shot.png", Mime: "image/png", Size: 10, Name: "shot.png"}},
			{Type: "attachment", Attachment: &core.AttachmentRef{Kind: "image", Ref: strings.Repeat("a", 64), Mime: "image/png", Size: 10, Name: "stored.png"}},
		},
	}}, nil)
	parts := result[0].Content.([]core.MessagePart)
	if parts[0].Text != "[Image: /tmp/shot.png]" {
		t.Fatalf("parts[0] = %q", parts[0].Text)
	}
	if parts[1].Text != "[Image attachment unavailable: stored.png]" {
		t.Fatalf("parts[1] = %q", parts[1].Text)
	}

	history := historyWithImage()
	snapshot, _ := json.Marshal(history)
	if got, _ := json.Marshal(ExternalizeHistoryAttachments(history)); string(got) != string(snapshot) {
		t.Fatalf("externalize without backend changed history: %s", got)
	}
	if got, _ := json.Marshal(RehydrateEditorStateAttachments(history)); string(got) != string(snapshot) {
		t.Fatalf("rehydrate without backend changed history: %s", got)
	}
}
