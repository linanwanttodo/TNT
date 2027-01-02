// 200 条记忆时的召回成本基准（翻译自 core/memory/benchmark.vitest.ts）。
// 断言是带余量的上限而不是目标；打印出的数字才是实际结果。
package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestMemoryRecallAt200Memories(t *testing.T) {
	const (
		today = "2026-12-24"
		count = 200
		runs  = 25
	)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cwd := filepath.Join(root, "project")
	dir := filepath.Join(home, "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	topics := []string{"deploy", "vitest", "eslint", "auth", "docker", "release"}
	for index := 0; index < count; index++ {
		topic := topics[index%len(topics)]
		body := fmt.Sprintf("Rule %d: %s note %s", index, topic, strings.Repeat("detail ", 40))
		content := strings.Join([]string{
			"---",
			fmt.Sprintf("description: %s note number %d about the %s pipeline", topic, index, topic),
			fmt.Sprintf("type: %s", map[bool]string{true: "feedback", false: "project"}[index%2 == 0]),
			fmt.Sprintf("updated: 2026-%02d-15", (index%12)+1),
			fmt.Sprintf("tags: [%s, ops]", topic),
			"---",
			body,
		}, "\n")
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("memory-%03d.md", index)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	locations := MemoryLocations(MemoryLocationOptions{Home: home, Cwd: cwd})

	measure := func(run func()) float64 {
		start := time.Now()
		run()
		return float64(time.Since(start).Nanoseconds()) / 1e6
	}
	median := func(values []float64) float64 {
		sorted := append([]float64(nil), values...)
		sort.Float64s(sorted)
		return sorted[len(sorted)/2]
	}

	build := func() string {
		scanned := ScanMemoryDirs(locations, ScanOptions{Today: today})
		index := BuildMemoryIndexCached(scanned.Headers)
		query := RecallQuery{Text: BuildQueryText("/src/deploy-service", "platform", "")}
		selected := SelectMemories(index, query, today, 5)
		text := RenderMemoryIndex(index.Headers, today)
		for _, entry := range selected {
			if full, ok := ReadMemoryEntry(entry.Header); ok {
				text += RenderMemoryRecallEntry(RecallTextEntryOf(full, entry.AgeDays), today)
			}
		}
		return text
	}

	text := build()
	coldScanTimes := make([]float64, 0, runs)
	warmScanTimes := make([]float64, 0, runs)
	warmBuildTimes := make([]float64, 0, runs)
	rankTimes := make([]float64, 0, runs)

	for run := 0; run < runs; run++ {
		ClearMemoryScanCache()
		coldScanTimes = append(coldScanTimes, measure(func() {
			ScanMemoryDirs(locations, ScanOptions{Today: today})
		}))
		warmScanTimes = append(warmScanTimes, measure(func() {
			ScanMemoryDirs(locations, ScanOptions{Today: today})
		}))
		warmBuildTimes = append(warmBuildTimes, measure(func() { build() }))
	}

	scanned := ScanMemoryDirs(locations, ScanOptions{Today: today})
	indexTimes := make([]float64, 0, runs)
	for run := 0; run < runs; run++ {
		indexTimes = append(indexTimes, measure(func() {
			BuildMemoryIndex(scanned.Headers)
		}))
	}
	ClearMemoryIndexCache()
	index := BuildMemoryIndex(scanned.Headers)
	query := RecallQuery{Text: "deploy vitest pipeline", Profile: MemoryProfileDebug}
	for run := 0; run < runs; run++ {
		rankTimes = append(rankTimes, measure(func() {
			SelectMemories(index, query, today, 5)
		}))
	}

	report := map[string]any{
		"memories":        len(index.Headers),
		"coldScanMs":      median(coldScanTimes),
		"warmScanMs":      median(warmScanTimes),
		"indexBuildMs":    median(indexTimes),
		"rankAndSelectMs": median(rankTimes),
		"warmBuildMs":     median(warmBuildTimes),
		"injectedChars":   len([]rune(text)),
	}
	encoded, _ := json.Marshal(report)
	t.Logf("memory benchmark: %s", encoded)

	if len(index.Headers) != count {
		t.Fatalf("headers = %d, want %d", len(index.Headers), count)
	}
	// CI 运行器负载有抖动，非 Windows 给 2 倍容差，Windows 给 4 倍。
	limit := func(ms float64) float64 {
		if runtime.GOOS == "windows" {
			return ms * 4
		}
		return ms * 2
	}
	if report["rankAndSelectMs"].(float64) >= limit(5) {
		t.Errorf("rankAndSelectMs = %v (limit %v)", report["rankAndSelectMs"], limit(5))
	}
	if report["warmBuildMs"].(float64) >= limit(15) {
		t.Errorf("warmBuildMs = %v (limit %v)", report["warmBuildMs"], limit(15))
	}
	if report["injectedChars"].(int) >= 8000 {
		t.Errorf("injectedChars = %v", report["injectedChars"])
	}
}
