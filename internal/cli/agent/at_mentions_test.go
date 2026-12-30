// `@path` 提及展开的单元测试。
// 来源：extensions/cli/src/agent/atMentions.test.ts
package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func writeMentionFile(t *testing.T, dir, relative, content string) string {
	t.Helper()
	target := filepath.Join(dir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return target
}

// attached 去掉报告“哪些提及没能附上”的块。
func attachedItems(result ExpandedMentions) []core.ContextItemWithID {
	out := []core.ContextItemWithID{}
	for _, item := range result.ContextItems {
		if item.Name != "unattached mentions" {
			out = append(out, item)
		}
	}
	return out
}

func newMentionDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestExpandMentions(t *testing.T) {
	t.Run("attaches a mentioned file and records it as read", func(t *testing.T) {
		dir := newMentionDir(t)
		file := writeMentionFile(t, dir, "src/a.ts", "export const a = 1;\n")

		result := ExpandMentions(context.Background(), "explain @src/a.ts quickly", dir, nil)

		if got := len(attachedItems(result)); got != 1 {
			t.Fatalf("attached = %d, want 1", got)
		}
		if result.ContextItems[0].Name != "src/a.ts" {
			t.Errorf("name = %q, want src/a.ts", result.ContextItems[0].Name)
		}
		if result.ContextItems[0].Content != "export const a = 1;\n" {
			t.Errorf("content = %q", result.ContextItems[0].Content)
		}
		if len(result.Notes) != 0 {
			t.Errorf("notes = %v, want empty", result.Notes)
		}
		if tools.ChangedSinceSeen(file) {
			t.Fatal("file reported changed right after being seen")
		}
		if err := os.WriteFile(file, []byte("export const a = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !tools.ChangedSinceSeen(file) {
			t.Error("change after the mention was not detected")
		}
	})

	t.Run("honours a line range", func(t *testing.T) {
		dir := newMentionDir(t)
		writeMentionFile(t, dir, "big.ts", strings.Join([]string{"l1", "l2", "l3", "l4"}, "\n"))

		result := ExpandMentions(context.Background(), "look at @big.ts:2-3", dir, nil)

		if result.ContextItems[0].Name != "big.ts:2-3" {
			t.Errorf("name = %q, want big.ts:2-3", result.ContextItems[0].Name)
		}
		if result.ContextItems[0].Content != "l2\nl3" {
			t.Errorf("content = %q, want l2\\nl3", result.ContextItems[0].Content)
		}
	})

	t.Run("attaches a directory as a listing", func(t *testing.T) {
		dir := newMentionDir(t)
		writeMentionFile(t, dir, "pkg/one.ts", "1\n")
		writeMentionFile(t, dir, "pkg/two.ts", "2\n")

		result := ExpandMentions(context.Background(), "@pkg/ where is it", dir, nil)

		if result.ContextItems[0].Name != "pkg/" {
			t.Errorf("name = %q, want pkg/", result.ContextItems[0].Name)
		}
		if result.ContextItems[0].Content != "one.ts\ntwo.ts" {
			t.Errorf("content = %q", result.ContextItems[0].Content)
		}
	})

	t.Run("keeps prose punctuation out of the path", func(t *testing.T) {
		dir := newMentionDir(t)
		writeMentionFile(t, dir, "note.md", "hello\n")

		result := ExpandMentions(context.Background(), "read @note.md.", dir, nil)

		if len(result.Notes) != 0 {
			t.Errorf("notes = %v, want empty", result.Notes)
		}
		if result.ContextItems[0].Name != "note.md" {
			t.Errorf("name = %q, want note.md", result.ContextItems[0].Name)
		}
	})

	t.Run("reports what it could not attach without editing what the user typed", func(t *testing.T) {
		dir := newMentionDir(t)
		writeMentionFile(t, dir, "real.ts", "ok\n")
		prompt := "compare @real.ts with @missing.ts"

		result := ExpandMentions(context.Background(), prompt, dir, nil)

		items := attachedItems(result)
		if len(items) != 1 || items[0].Name != "real.ts" {
			t.Fatalf("attached = %+v, want only real.ts", items)
		}
		if len(result.Notes) == 0 || !strings.Contains(result.Notes[0], "@missing.ts") ||
			!strings.Contains(result.Notes[0], "not found") {
			t.Fatalf("notes = %v", result.Notes)
		}
		report := findReport(result)
		if report == nil || !strings.Contains(report.Content, "@missing.ts") {
			t.Fatalf("unattached mentions report missing or wrong: %+v", report)
		}
	})

	t.Run("refuses a binary file", func(t *testing.T) {
		dir := newMentionDir(t)
		writeMentionFile(t, dir, "blob.bin", "\x00\x01binary")

		result := ExpandMentions(context.Background(), "@blob.bin", dir, nil)

		if got := len(attachedItems(result)); got != 0 {
			t.Fatalf("attached = %d, want 0", got)
		}
		if len(result.Notes) == 0 || !strings.Contains(result.Notes[0], "binary file") {
			t.Fatalf("notes = %v", result.Notes)
		}
	})

	t.Run("truncates a long file and says so", func(t *testing.T) {
		dir := newMentionDir(t)
		lines := make([]string, 2500)
		for i := range lines {
			lines[i] = fmt.Sprintf("l%d", i)
		}
		writeMentionFile(t, dir, "long.ts", strings.Join(lines, "\n"))

		result := ExpandMentions(context.Background(), "@long.ts", dir, nil)

		if !strings.Contains(result.ContextItems[0].Description, "first 2000 of 2500 lines") {
			t.Errorf("description = %q", result.ContextItems[0].Description)
		}
		if got := len(strings.Split(result.ContextItems[0].Content, "\n")); got != 2000 {
			t.Errorf("content lines = %d, want 2000", got)
		}
	})

	t.Run("caps how much one prompt can pull in", func(t *testing.T) {
		dir := newMentionDir(t)
		tokens := make([]string, 10)
		for i := 0; i < 10; i++ {
			writeMentionFile(t, dir, fmt.Sprintf("f%d.ts", i), fmt.Sprintf("export const n = %d;\n", i))
			tokens[i] = fmt.Sprintf("@f%d.ts", i)
		}

		result := ExpandMentions(context.Background(), strings.Join(tokens, " "), dir, nil)

		if got := len(attachedItems(result)); got != 8 {
			t.Errorf("attached = %d, want 8", got)
		}
		if len(result.Notes) != 2 {
			t.Fatalf("notes = %v, want 2", result.Notes)
		}
		if !strings.Contains(result.Notes[0], "more than 8 mentions") {
			t.Errorf("note = %q", result.Notes[0])
		}
	})

	t.Run("spends one shared budget across the prompt", func(t *testing.T) {
		dir := newMentionDir(t)
		big := strings.Repeat("x", 130000)
		for _, name := range []string{"a.ts", "b.ts", "c.ts", "d.ts"} {
			writeMentionFile(t, dir, name, big)
		}

		result := ExpandMentions(context.Background(), "@a.ts @b.ts @c.ts @d.ts", dir, nil)

		items := attachedItems(result)
		lengths := make([]int, 0, len(items))
		for _, item := range items {
			lengths = append(lengths, len(item.Content))
		}
		want := []int{100000, 100000, 50000}
		if fmt.Sprint(lengths) != fmt.Sprint(want) {
			t.Fatalf("content lengths = %v, want %v", lengths, want)
		}
		if !strings.Contains(items[2].Description, "cut at the 250,000-character budget") {
			t.Errorf("description = %q", items[2].Description)
		}
		if len(result.Notes) == 0 || !strings.Contains(result.Notes[0], "already fills 250,000 characters") {
			t.Fatalf("notes = %v", result.Notes)
		}
	})

	t.Run("does not attach twice what the interface already attached", func(t *testing.T) {
		dir := newMentionDir(t)
		picked := writeMentionFile(t, dir, "picked.ts", "const picked = 1;\n")
		already := []core.ContextItemWithID{{
			ID: core.ContextItemID{ProviderTitle: "file", ItemID: picked},
			ContextItem: core.ContextItem{
				Name:        "picked.ts",
				Description: "attached in the UI",
				Content:     "const picked = 1;\n",
				URI:         &core.ContextItemUri{Type: "file", Value: "file://" + picked},
			},
		}}

		result := ExpandMentions(context.Background(), "what about @picked.ts", dir, already)

		if len(result.ContextItems) != 0 {
			t.Errorf("context items = %+v, want none", result.ContextItems)
		}
		if len(result.Notes) != 0 {
			t.Errorf("notes = %v, want none", result.Notes)
		}
	})

	t.Run("does not treat an address or an email as a path", func(t *testing.T) {
		dir := newMentionDir(t)

		result := ExpandMentions(context.Background(), "ssh user@host and git@github.com:x/y", dir, nil)

		if len(result.ContextItems) != 0 || len(result.Notes) != 0 {
			t.Errorf("items = %+v notes = %v, want none", result.ContextItems, result.Notes)
		}
	})

	t.Run("references a mentioned image by path instead of reading it as text", func(t *testing.T) {
		dir := newMentionDir(t)
		file := writeMentionFile(t, dir, "shot.png", "\x89PNG\x00binary")

		result := ExpandMentions(context.Background(), "look @shot.png", dir, nil)

		if len(result.Attachments) != 1 {
			t.Fatalf("attachments = %+v, want 1", result.Attachments)
		}
		ref := result.Attachments[0]
		if ref.Kind != "image" || ref.Path != file || ref.Name != "shot.png" {
			t.Errorf("attachment = %+v", ref)
		}
		if got := len(attachedItems(result)); got != 0 {
			t.Errorf("attached = %d, want 0", got)
		}
		if len(result.Notes) != 0 {
			t.Errorf("notes = %v, want none", result.Notes)
		}
	})
}

func findReport(result ExpandedMentions) *core.ContextItemWithID {
	for i := range result.ContextItems {
		if result.ContextItems[i].Name == "unattached mentions" {
			return &result.ContextItems[i]
		}
	}
	return nil
}

func TestContentWithAttachments(t *testing.T) {
	ref := core.AttachmentRef{Kind: "image", Path: "/tmp/a.png", Mime: "image/png", Size: 3, Name: "a.png"}

	if got := ContentWithAttachments("hello", nil); got != "hello" {
		t.Errorf("no attachments should return content unchanged, got %v", got)
	}
	textAndRef := ContentWithAttachments("hello", []core.AttachmentRef{ref})
	parts, ok := textAndRef.([]core.MessagePart)
	if !ok || len(parts) != 2 || parts[0].Type != "text" || parts[1].Type != "attachment" {
		t.Errorf("string content = %#v", textAndRef)
	}
	emptyText := ContentWithAttachments("", []core.AttachmentRef{ref})
	parts, ok = emptyText.([]core.MessagePart)
	if !ok || len(parts) != 1 || parts[0].Type != "attachment" {
		t.Errorf("empty string content = %#v", emptyText)
	}
	existing := ContentWithAttachments([]core.MessagePart{{Type: "text", Text: "x"}}, []core.AttachmentRef{ref})
	parts, ok = existing.([]core.MessagePart)
	if !ok || len(parts) != 2 || parts[0].Text != "x" {
		t.Errorf("parts content = %#v", existing)
	}
}

func TestIsImageFilePath(t *testing.T) {
	cases := map[string]bool{
		"shot.PNG": true, "a.jpeg": true, "a.webp": true, "a.txt": false, "a": false,
	}
	for name, want := range cases {
		if got := IsImageFilePath(name); got != want {
			t.Errorf("IsImageFilePath(%q) = %v, want %v", name, got, want)
		}
	}
}
