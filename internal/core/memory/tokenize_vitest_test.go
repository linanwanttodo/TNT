// 记忆 tokenizer 与倒排索引的单元测试（翻译自 core/memory/tokenize.vitest.ts）。
package memory

import (
	"reflect"
	"sort"
	"testing"
)

func testHeader(slug string, mutate func(*MemoryHeader)) MemoryHeader {
	header := MemoryHeader{
		Slug:       slug,
		FilePath:   "/memory/" + slug + ".md",
		Scope:      MemoryScopeGlobal,
		Type:       MemoryHeaderTypeProject,
		Tags:       []string{},
		Updated:    "2026-12-01",
		Supersedes: []string{},
	}
	if mutate != nil {
		mutate(&header)
	}
	return header
}

func TestMemoryTokenVariants(t *testing.T) {
	table := []struct {
		left, right string
		same        bool
	}{
		{"backup", "backups", true},
		{"test", "tests", true},
		{"cache", "caching", true},
		{"cache", "cached", true},
		{"commit", "commits", true},
		{"retry", "retries", true},
		{"retry", "retried", true},
		{"password", "pass", false},
		{"1Password", "pass", false},
		{"pool", "poll", false},
		{"code", "cookie", false},
		{"install", "installed", true},
	}
	for _, tc := range table {
		left := NormalizeTokens(tc.left, 64)
		right := NormalizeTokens(tc.right, 64)
		if len(left) == 0 || len(right) == 0 {
			t.Fatalf("expected tokens for %q and %q", tc.left, tc.right)
		}
		same := left[0] == right[0]
		if same != tc.same {
			t.Errorf("NormalizeTokens(%q)=%q vs %q=%q, same=%v want %v", tc.left, left[0], tc.right, right[0], same, tc.same)
		}
	}
}

func TestMemoryTokenNormalisation(t *testing.T) {
	if got := NormalizeTokens("vitest4Forks_pool-usage", 64); !reflect.DeepEqual(got, []string{"vitest4", "fork", "pool", "usag"}) {
		t.Errorf("camel split: %v", got)
	}
	if got := NormalizeTokens("node20 v2 1", 64); !reflect.DeepEqual(got, []string{"node20", "v2"}) {
		t.Errorf("digit run: %v", got)
	}
	if got := NormalizeTokens("the test for this is and it was", 64); !reflect.DeepEqual(got, []string{"test"}) {
		t.Errorf("stopwords: %v", got)
	}
	input := ""
	for i := 0; i < 80; i++ {
		input += "deploy "
	}
	input += "rollback"
	if got := NormalizeTokens(input, 64); !reflect.DeepEqual(got, []string{"deploy", "rollback"}) {
		t.Errorf("dedupe: %v", got)
	}
	if got := NormalizeTokens("", 64); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
	if got := NormalizeTokens("--- ,, !!!", 64); len(got) != 0 {
		t.Errorf("punctuation: %v", got)
	}
	for _, word := range []string{"es", "ment", "ings", "e", "s"} {
		if len(StemToken(word)) > len(word) {
			t.Errorf("stem grew %q -> %q", word, StemToken(word))
		}
	}
}

func TestMemoryInvertedIndex(t *testing.T) {
	index := BuildMemoryIndex([]MemoryHeader{
		testHeader("vitest-forks-pool", func(h *MemoryHeader) {
			h.Description = "Integration tests use the forks pool"
			h.Tags = []string{"ci"}
		}),
	})
	keys := make([]string, 0, len(index.Postings))
	for token := range index.Postings {
		keys = append(keys, token)
	}
	sort.Strings(keys)
	want := []string{"ci", "fork", "integration", "pool", "test", "use", "vitest"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("postings keys = %v, want %v", keys, want)
	}
	if got := index.Postings["ci"]; !reflect.DeepEqual(got, []string{"vitest-forks-pool"}) {
		t.Errorf("postings[ci] = %v", got)
	}

	ordered := BuildMemoryIndex([]MemoryHeader{
		testHeader("b", func(h *MemoryHeader) { h.Updated = "2026-12-01" }),
		testHeader("a", func(h *MemoryHeader) { h.Updated = "2026-12-01" }),
		testHeader("c", func(h *MemoryHeader) { h.Updated = "2026-12-20" }),
	})
	slugs := make([]string, 0, len(ordered.Headers))
	for _, h := range ordered.Headers {
		slugs = append(slugs, h.Slug)
	}
	if !reflect.DeepEqual(slugs, []string{"c", "a", "b"}) {
		t.Errorf("header order = %v", slugs)
	}
}
