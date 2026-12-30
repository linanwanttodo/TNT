// 写屏障：同文件串行不丢更新、不同文件并行、Write 与 Edit 同名文件串行。
// 来源：extensions/cli/src/tools/specs/writeBarrier.test.ts
package specs_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
)

func slotsFor(name string, args map[string]any) []string {
	claim := specs.ClaimForToolCall(name, args)
	if claim.Exclusive {
		return []string{specs.GlobalSlot}
	}
	return claim.Keys
}

func TestWriteBarrier(t *testing.T) {
	ctx := context.Background()

	t.Run("serializes two edits to the same file", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		file := map[string]any{"file_path": "src/a.ts"}
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		firstDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Edit", file), func() error {
				mu.Lock()
				order = append(order, "first-start")
				mu.Unlock()
				close(started)
				<-release
				mu.Lock()
				order = append(order, "first-end")
				mu.Unlock()
				return nil
			}, ctx)
			close(firstDone)
		}()
		<-started
		secondDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Edit", file), func() error {
				mu.Lock()
				order = append(order, "second-start")
				mu.Unlock()
				return nil
			}, ctx)
			close(secondDone)
		}()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		if len(order) != 1 || order[0] != "first-start" {
			t.Fatalf("order before release = %v", order)
		}
		mu.Unlock()
		close(release)
		<-firstDone
		<-secondDone
		mu.Lock()
		want := []string{"first-start", "first-end", "second-start"}
		if len(order) != len(want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
		for i := range want {
			if order[i] != want[i] {
				t.Fatalf("order = %v, want %v", order, want)
			}
		}
		mu.Unlock()
	})

	t.Run("does not lose an update when two edits race on one file", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		file := map[string]any{"file_path": "src/a.ts"}
		content := "0"
		var mu sync.Mutex
		appendValue := func(value string) func() error {
			return func() error {
				mu.Lock()
				current := content
				mu.Unlock()
				time.Sleep(5 * time.Millisecond)
				mu.Lock()
				content = current + value
				mu.Unlock()
				return nil
			}
		}
		// 先让第一笔编辑进入任务再启动第二笔，确保串行顺序为 a → b（与 TS 的
		// 调用顺序一致，避免 goroutine 调度的不确定性）。
		firstStarted := make(chan struct{})
		firstDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Edit", file), func() error {
				close(firstStarted)
				return appendValue("a")()
			}, ctx)
			close(firstDone)
		}()
		<-firstStarted
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = gate.Run(slotsFor("Edit", file), appendValue("b"), ctx)
		}()
		wg.Wait()
		<-firstDone
		if content != "0ab" {
			t.Fatalf("content = %q, want 0ab", content)
		}
	})

	t.Run("runs edits to different files in parallel", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		firstDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Edit", map[string]any{"file_path": "src/a.ts"}), func() error {
				mu.Lock()
				order = append(order, "a-start")
				mu.Unlock()
				close(started)
				<-release
				mu.Lock()
				order = append(order, "a-end")
				mu.Unlock()
				return nil
			}, ctx)
			close(firstDone)
		}()
		<-started
		if err := gate.Run(slotsFor("Edit", map[string]any{"file_path": "src/b.ts"}), func() error {
			mu.Lock()
			order = append(order, "b-start")
			mu.Unlock()
			return nil
		}, ctx); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if len(order) != 2 || order[0] != "a-start" || order[1] != "b-start" {
			t.Fatalf("order = %v", order)
		}
		mu.Unlock()
		close(release)
		<-firstDone
	})

	t.Run("serializes Write and Edit when they name the same file", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		writeDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Write", map[string]any{"filepath": "src/a.ts", "content": "x"}), func() error {
				mu.Lock()
				order = append(order, "write-start")
				mu.Unlock()
				close(started)
				<-release
				mu.Lock()
				order = append(order, "write-end")
				mu.Unlock()
				return nil
			}, ctx)
			close(writeDone)
		}()
		<-started
		editDone := make(chan struct{})
		go func() {
			_ = gate.Run(slotsFor("Edit", map[string]any{"file_path": "src/a.ts"}), func() error {
				mu.Lock()
				order = append(order, "edit-start")
				mu.Unlock()
				return nil
			}, ctx)
			close(editDone)
		}()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		if len(order) != 1 || order[0] != "write-start" {
			t.Fatalf("order = %v", order)
		}
		mu.Unlock()
		close(release)
		<-writeDone
		<-editDone
		mu.Lock()
		want := []string{"write-start", "write-end", "edit-start"}
		if len(order) != len(want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
		for i := range want {
			if order[i] != want[i] {
				t.Fatalf("order = %v, want %v", order, want)
			}
		}
		mu.Unlock()
	})
}
