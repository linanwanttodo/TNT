// 记忆目录扫描、归档与正文读取的单元测试（翻译自 core/memory/scan.vitest.ts）。
package memory

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

const scanToday = "2026-12-24"

type scanFixture struct {
	root string
	home string
	cwd  string
}

func newScanFixture(t *testing.T) *scanFixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	return &scanFixture{root: root, home: home, cwd: cwd}
}

func (f *scanFixture) write(t *testing.T, relative, content string) string {
	t.Helper()
	filePath := filepath.Join(f.root, relative)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return filePath
}

func (f *scanFixture) locations(activeTeam string) []MemoryLocation {
	return MemoryLocations(MemoryLocationOptions{Home: f.home, Cwd: f.cwd, ActiveTeam: activeTeam})
}

func TestScanReadsFrontmatter(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "project/.tnt/memory/vitest-pool.md", strings.Join([]string{
		"---",
		"description: Integration tests need the forks pool",
		"type: feedback",
		"updated: 2026-12-20",
		"created: 2026-10-01",
		"expires: 2027-03-01",
		"tags: [test, ci]",
		"supersedes: [old-vitest]",
		"---",
		"Use vitest run --pool=forks.",
		"",
	}, "\n"))

	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if len(result.Headers) != 1 {
		t.Fatalf("headers = %d", len(result.Headers))
	}
	h := result.Headers[0]
	if h.Slug != "vitest-pool" || h.Scope != MemoryScopeProject || h.Type != MemoryHeaderTypeFeedback ||
		h.Description != "Integration tests need the forks pool" || h.Updated != "2026-12-20" ||
		h.Created != "2026-10-01" || h.Expires != "2027-03-01" {
		t.Errorf("header = %+v", h)
	}
	if !reflect.DeepEqual(h.Tags, []string{"test", "ci"}) || !reflect.DeepEqual(h.Supersedes, []string{"old-vitest"}) {
		t.Errorf("lists = tags %v supersedes %v", h.Tags, h.Supersedes)
	}
}

func TestScanLegacyFallback(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/handwritten.md", "Always run the typecheck before pushing.\n")
	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if len(result.Headers) != 1 {
		t.Fatalf("headers = %d", len(result.Headers))
	}
	h := result.Headers[0]
	if h.Slug != "handwritten" || h.Type != MemoryHeaderTypeLegacy || h.Description != "Always run the typecheck before pushing." {
		t.Errorf("header = %+v", h)
	}
	if len(h.Updated) != 10 || h.Updated[4] != '-' || h.Updated[7] != '-' {
		t.Errorf("updated should be an ISO date: %q", h.Updated)
	}
}

func TestScanSurvivesBrokenYAMLAndDirectory(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/broken.md", "---\ndescription: [unclosed\ntype: feedback\n---\nbody\n")
	if err := os.MkdirAll(filepath.Join(f.home, "memory", "not-a-memory.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.write(t, "home/memory/ok.md", "---\ndescription: fine\ntype: project\n---\nbody\n")
	if err := os.MkdirAll(filepath.Join(f.cwd, ".tnt", "memory"), 0o755); err != nil {
		t.Fatal(err)
	}

	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	slugs := make([]string, 0, len(result.Headers))
	for _, h := range result.Headers {
		slugs = append(slugs, h.Slug)
	}
	sort.Strings(slugs)
	if !reflect.DeepEqual(slugs, []string{"broken", "ok"}) {
		t.Errorf("slugs = %v", slugs)
	}
	for _, h := range result.Headers {
		if _, ok := ReadMemoryEntry(h); !ok {
			t.Errorf("readMemoryEntry failed for %s", h.Slug)
		}
	}
}

func TestScanSkipsArchiveDirectory(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/active.md", "---\ndescription: active\ntype: project\n---\nbody\n")
	f.write(t, "home/memory/archive/retired.md", "---\ndescription: retired\ntype: project\n---\nbody\n")
	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if len(result.Headers) != 1 || result.Headers[0].Slug != "active" {
		t.Errorf("headers = %+v", result.Headers)
	}
}

func TestScanDropsExpiredMemory(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/expired.md", "---\ndescription: old deploy steps\ntype: project\nupdated: 2026-01-01\nexpires: 2026-06-01\n---\nbody\n")
	f.write(t, "home/memory/fresh.md", "---\ndescription: new deploy steps\ntype: project\n---\nbody\n")
	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if got := headerSlugs(result.Headers); !reflect.DeepEqual(got, []string{"fresh"}) {
		t.Errorf("headers = %v", got)
	}
	index := BuildMemoryIndex(result.Headers)
	ranked := RankMemories(index, RecallQuery{Text: "deploy steps"}, scanToday)
	if len(ranked) != 1 || ranked[0].Header.Slug != "fresh" {
		t.Errorf("ranked = %+v", ranked)
	}
}

func TestScanProjectOverridesGlobal(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/deploy.md", "---\ndescription: global deploy\ntype: project\n---\nglobal\n")
	f.write(t, "project/.tnt/memory/deploy.md", "---\ndescription: project deploy\ntype: project\n---\nproject\n")
	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if len(result.Headers) != 1 {
		t.Fatalf("headers = %d", len(result.Headers))
	}
	h := result.Headers[0]
	if h.Slug != "deploy" || h.Scope != MemoryScopeProject || h.Description != "project deploy" {
		t.Errorf("header = %+v", h)
	}
}

func TestScanTeamMemoryOnlyForActiveTeam(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/teams/platform/memory/review-deadline.md", "---\ndescription: reviews land within a day\ntype: project\n---\nbody\n")
	if result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday}); len(result.Headers) != 0 {
		t.Errorf("no team active, got %+v", result.Headers)
	}
	withTeam := ScanMemoryDirs(f.locations("platform"), ScanOptions{Today: scanToday})
	if len(withTeam.Headers) != 1 {
		t.Fatalf("headers = %d", len(withTeam.Headers))
	}
	h := withTeam.Headers[0]
	if h.Scope != MemoryScopeTeam || h.Team != "platform" {
		t.Errorf("header = %+v", h)
	}
}

func TestScanReadsBodyForInjectedEntries(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/body.md", "---\ndescription: has a body\ntype: project\n---\nBODY-LINE-ONE\nBODY-LINE-TWO\n")
	result := ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday})
	if len(result.Headers) != 1 {
		t.Fatalf("headers = %d", len(result.Headers))
	}
	entry, ok := ReadMemoryEntry(result.Headers[0])
	if !ok || entry.Body != "BODY-LINE-ONE\nBODY-LINE-TWO" {
		t.Errorf("entry body = %q ok=%v", entry.Body, ok)
	}
}

func TestScanFindsStoredMemoryFromSessionWords(t *testing.T) {
	f := newScanFixture(t)
	f.write(t, "home/memory/backups.md", "---\ndescription: Database backup runs nightly with pg_dump\ntype: project\ntags: [ops]\n---\nbody\n")
	index := BuildMemoryIndex(ScanMemoryDirs(f.locations(""), ScanOptions{Today: scanToday}).Headers)
	if got := NormalizeTokens("backup", 64); !reflect.DeepEqual(got, []string{"backup"}) {
		t.Errorf("normalize = %v", got)
	}
	ranked := RankMemories(index, RecallQuery{Text: "backup"}, scanToday)
	slugs := make([]string, 0, len(ranked))
	for _, entry := range ranked {
		slugs = append(slugs, entry.Header.Slug)
	}
	if !reflect.DeepEqual(slugs, []string{"backups"}) {
		t.Errorf("ranked = %v", slugs)
	}
}
