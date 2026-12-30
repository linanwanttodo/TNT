// 记忆写入与命名校验的单元测试（翻译自 core/memory/write.vitest.ts）。
package memory

import (
	"strings"
	"testing"
	"time"
)

func TestWriteMemoryRoundTrip(t *testing.T) {
	formatted := FormatMemoryFile(NewMemory{
		Description: "Integration tests need the forks pool",
		Body:        "Because the threads pool runs out of memory on CI.",
		Type:        MemoryTypeFeedback,
		Tags:        []string{"Test", "ci"},
		Now:         time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
	})
	if len(formatted.Problems) != 0 || formatted.Content == nil {
		t.Fatalf("unexpected problems: %v", formatted.Problems)
	}
	entry := ParseMemory(*formatted.Content, MemoryFileInput{
		FilePath: "/memory/vitest-pool.md",
		Scope:    MemoryScopeProject,
		MtimeMs:  float64(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC).UnixMilli()),
		Bytes:    int64(len(*formatted.Content)),
	})
	if entry.Slug != "vitest-pool" || entry.Description != "Integration tests need the forks pool" ||
		entry.Type != MemoryHeaderTypeFeedback || entry.Updated != "2026-12-24" ||
		entry.Body != "Because the threads pool runs out of memory on CI." {
		t.Errorf("unexpected entry: %+v", entry)
	}
	if len(entry.Tags) != 2 || entry.Tags[0] != "test" || entry.Tags[1] != "ci" {
		t.Errorf("tags = %v", entry.Tags)
	}
}

func TestWriteMemoryQuotesYAMLMisreads(t *testing.T) {
	formatted := FormatMemoryFile(NewMemory{
		Description: "Rollback: keep the previous image tag",
		Body:        "Body",
		Type:        MemoryTypeProject,
	})
	if formatted.Content == nil || !strings.Contains(*formatted.Content, `description: "Rollback: keep the previous image tag"`) {
		t.Fatalf("expected quoted description, got %v", formatted.Content)
	}
	entry := ParseMemory(*formatted.Content, MemoryFileInput{FilePath: "/memory/rollback.md", Scope: MemoryScopeProject})
	if entry.Description != "Rollback: keep the previous image tag" {
		t.Errorf("description = %q", entry.Description)
	}
}

func TestWriteMemoryQuotesNonStringScalars(t *testing.T) {
	for _, description := range []string{"true", "123", "null", "2026-12-24"} {
		formatted := FormatMemoryFile(NewMemory{Description: description, Body: "Body", Type: MemoryTypeProject})
		if formatted.Content == nil {
			t.Fatalf("no content for %q", description)
		}
		entry := ParseMemory(*formatted.Content, MemoryFileInput{FilePath: "/memory/scalar.md", Scope: MemoryScopeProject})
		if entry.Description != description {
			t.Errorf("round-trip %q -> %q", description, entry.Description)
		}
	}
}

func TestWriteMemoryRefusesOversizeBody(t *testing.T) {
	formatted := FormatMemoryFile(NewMemory{
		Description: "Too long",
		Body:        strings.Repeat("x", 4001),
		Type:        MemoryTypeProject,
	})
	if formatted.Content != nil {
		t.Fatal("expected no content")
	}
	if !strings.Contains(strings.Join(formatted.Problems, " "), "over the 4000 limit") {
		t.Errorf("problems = %v", formatted.Problems)
	}
}

func TestWriteMemoryRequiresDescriptionAndBody(t *testing.T) {
	if problems := FormatMemoryFile(NewMemory{Description: "  ", Body: "b", Type: MemoryTypeProject}).Problems; !containsString(problems, "a memory needs a description") {
		t.Errorf("problems = %v", problems)
	}
	if problems := FormatMemoryFile(NewMemory{Description: "d", Body: "  ", Type: MemoryTypeProject}).Problems; !containsString(problems, "a memory needs a body") {
		t.Errorf("problems = %v", problems)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestMemoryNames(t *testing.T) {
	if got := Slugify("Integration tests need the forks pool on CI"); got != "integration-tests-need-the-forks-pool" {
		t.Errorf("slugify = %q", got)
	}
	if got := Slugify("---"); got != "memory" {
		t.Errorf("slugify punctuation = %q", got)
	}
	if got := Slugify("1Password keeps the vault"); got != "1password-keeps-the-vault" {
		t.Errorf("slugify digit = %q", got)
	}

	if !IsSafeTeamName("platform") || !IsSafeTeamName("team-1.2") {
		t.Error("expected safe team names")
	}
	for _, bad := range []string{"../escape", "a/b", ""} {
		if IsSafeTeamName(bad) {
			t.Errorf("%q should be rejected", bad)
		}
	}

	if !IsWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/a.md") {
		t.Error("a.md should be within memory dir")
	}
	if !IsWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/a/b.md") {
		t.Error("nested file should be within memory dir")
	}
	if IsWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory-evil/a.md") {
		t.Error("sibling prefix must be rejected")
	}
	if IsWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory/../x.md") {
		t.Error("traversal must be rejected")
	}
	if IsWithinMemoryDir("/home/u/.tnt/memory", "/home/u/.tnt/memory") {
		t.Error("directory itself must be rejected")
	}
}
