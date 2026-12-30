// BatchedRotatingAppendWriter 的移植测试，覆盖批量刷盘、轮转、总量上限、
// 错误容忍、扫描间隔和退出/丢弃语义。
//
// 来源：core/data/devDataWriter.vitest.ts
package data

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestFile(t *testing.T) (root, versionDir, fp string) {
	t.Helper()
	root = t.TempDir()
	versionDir = filepath.Join(root, "0.2.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fp = filepath.Join(versionDir, "tokensGenerated.jsonl")
	return
}

func TestBatchesLinesAndWritesOnFlush(t *testing.T) {
	_, _, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	w.Append(fp, `{"a":1}`)
	w.Append(fp, `{"a":2}`)
	if _, err := os.Stat(fp); !os.IsNotExist(err) {
		t.Fatalf("file must not exist before flush")
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"a\":1}\n{\"a\":2}\n" {
		t.Fatalf("unexpected contents %q", string(data))
	}
}

func TestRotatesAtFileCapAndKeepsOnlyMaxFiles(t *testing.T) {
	_, versionDir, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{MaxFileBytes: 100, MaxFiles: 3, FlushIntervalMs: 60_000})
	line := func(n int) string {
		return `{"n":` + string(rune('0'+n)) + `,"pad":"` + strings.Repeat("x", 40) + `"}`
	}
	for batch := 0; batch < 6; batch++ {
		w.Append(fp, line(batch))
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		files = append(files, e.Name())
	}
	sort.Strings(files)
	want := []string{"tokensGenerated.jsonl", "tokensGenerated.jsonl.1", "tokensGenerated.jsonl.2"}
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("files=%v want %v", files, want)
	}
	for _, name := range files {
		info, err := os.Stat(filepath.Join(versionDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() >= 200 {
			t.Fatalf("rotated file %s too large: %d", name, info.Size())
		}
	}
	data, _ := os.ReadFile(fp)
	if !strings.Contains(string(data), `"n":5`) {
		t.Fatalf("newest batch missing from active file: %q", string(data))
	}
}

func TestDeletesOldestRotatedFilesForTotalCap(t *testing.T) {
	_, versionDir, fp := newTestFile(t)
	old := filepath.Join(versionDir, "autocomplete.jsonl.1")
	newer := filepath.Join(versionDir, "autocomplete.jsonl.2")
	if err := os.WriteFile(old, []byte(strings.Repeat("x", 600)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, []byte(strings.Repeat("x", 600)), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Minute)
	_ = os.Chtimes(old, past, past)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{MaxTotalBytes: 1000, FlushIntervalMs: 60_000})
	w.Append(fp, `{"a":1}`)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old rotated file should be deleted")
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatalf("newer rotated file should remain: %v", err)
	}
	if _, err := os.Stat(fp); err != nil {
		t.Fatalf("active file should remain: %v", err)
	}
}

func TestNeverThrowsOnUnwritableDir(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	w.Append(filepath.Join(blocker, "0.2.0", "x.jsonl"), `{"a":1}`)
	if err := w.Flush(); err != nil {
		t.Fatalf("flush must swallow write errors: %v", err)
	}
}

func TestDoesNotRescanWholeDirectoryEveryFlush(t *testing.T) {
	_, versionDir, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{MaxTotalBytes: 1000, FlushIntervalMs: 60_000, CapScanIntervalMs: 60_000})
	w.Append(fp, `{"a":1}`)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	rotated := filepath.Join(versionDir, "autocomplete.jsonl.1")
	if err := os.WriteFile(rotated, []byte(strings.Repeat("x", 2000)), 0o644); err != nil {
		t.Fatal(err)
	}
	w.Append(fp, `{"a":2}`)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rotated); err != nil {
		t.Fatalf("rotated file should not be rescanned within interval: %v", err)
	}
}

func TestFlushSyncAndDiscard(t *testing.T) {
	_, _, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	w.Append(fp, `{"a":1}`)
	w.FlushSync()
	data, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"a\":1}\n" {
		t.Fatalf("unexpected contents %q", string(data))
	}
	w.Append(fp, `{"a":2}`)
	w.Discard()
	w.FlushSync()
	data, _ = os.ReadFile(fp)
	if string(data) != "{\"a\":1}\n" {
		t.Fatalf("discard must drop queued line, got %q", string(data))
	}
}

func TestFlushSyncLandsInFlightBatch(t *testing.T) {
	_, _, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	original := mkdirAllFile
	mkdirAllFile = func(path string, perm os.FileMode) error {
		once.Do(func() {
			close(entered)
			<-release
		})
		return original(path, perm)
	}
	defer func() { mkdirAllFile = original }()

	w.Append(fp, `{"a":1}`)
	done := make(chan struct{})
	go func() {
		_ = w.Flush()
		close(done)
	}()
	<-entered
	w.FlushSync()
	data, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"a\":1}\n" {
		t.Fatalf("unexpected contents %q", string(data))
	}
	close(release)
	<-done
	data, _ = os.ReadFile(fp)
	if string(data) != "{\"a\":1}\n" {
		t.Fatalf("cancelled batch must not append twice, got %q", string(data))
	}
}

func TestDiscardCancelsInFlightBatch(t *testing.T) {
	_, _, fp := newTestFile(t)
	w := NewBatchedRotatingAppendWriter(DevDataWriterOptions{FlushIntervalMs: 60_000})
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	original := mkdirAllFile
	mkdirAllFile = func(path string, perm os.FileMode) error {
		once.Do(func() {
			close(entered)
			<-release
		})
		return original(path, perm)
	}
	defer func() { mkdirAllFile = original }()
	w.Append(fp, `{"a":1}`)
	done := make(chan struct{})
	go func() {
		_ = w.Flush()
		close(done)
	}()
	<-entered
	w.Discard()
	close(release)
	<-done
	if _, err := os.Stat(fp); !os.IsNotExist(err) {
		t.Fatalf("discarded in-flight batch must not write file")
	}
}
