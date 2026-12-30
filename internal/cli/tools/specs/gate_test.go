// 执行闸门：同键串行、异键并发、全局槽、异常释放、超时记录。
// 来源：extensions/cli/src/tools/specs/gate.test.ts
package specs_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
)

func TestExecutionGate(t *testing.T) {
	ctx := context.Background()

	t.Run("runs calls with no slots immediately", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		var wg sync.WaitGroup
		for _, label := range []string{"a", "b"} {
			wg.Add(1)
			go func(label string) {
				defer wg.Done()
				_ = gate.Run(nil, func() error {
					mu.Lock()
					order = append(order, label)
					mu.Unlock()
					return nil
				}, ctx)
			}(label)
		}
		wg.Wait()
		if len(order) != 2 {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("serializes two calls that claim the same key", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		doneA := make(chan struct{})
		go func() {
			_ = gate.Run([]string{"src/a.ts"}, func() error {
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
			close(doneA)
		}()
		<-started
		doneB := make(chan struct{})
		go func() {
			_ = gate.Run([]string{"src/a.ts"}, func() error {
				mu.Lock()
				order = append(order, "b-start")
				mu.Unlock()
				return nil
			}, ctx)
			close(doneB)
		}()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		if len(order) != 1 || order[0] != "a-start" {
			t.Fatalf("before release order = %v", order)
		}
		mu.Unlock()
		close(release)
		<-doneA
		<-doneB
		mu.Lock()
		want := []string{"a-start", "a-end", "b-start"}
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

	t.Run("lets calls on different keys overlap", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		aDone := make(chan struct{})
		go func() {
			_ = gate.Run([]string{"src/a.ts"}, func() error {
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
			close(aDone)
		}()
		<-started
		if err := gate.Run([]string{"src/b.ts"}, func() error {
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
		<-aDone
	})

	t.Run("serializes everything that holds the global slot", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		var mu sync.Mutex
		order := []string{}
		release := make(chan struct{})
		started := make(chan struct{})
		aDone := make(chan struct{})
		go func() {
			_ = gate.Run([]string{specs.GlobalSlot}, func() error {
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
			close(aDone)
		}()
		<-started
		bDone := make(chan struct{})
		go func() {
			_ = gate.Run([]string{specs.GlobalSlot}, func() error {
				mu.Lock()
				order = append(order, "b-start")
				mu.Unlock()
				return nil
			}, ctx)
			close(bDone)
		}()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		if len(order) != 1 {
			t.Fatalf("order = %v", order)
		}
		mu.Unlock()
		close(release)
		<-aDone
		<-bDone
		mu.Lock()
		if len(order) != 3 || order[1] != "a-end" || order[2] != "b-start" {
			t.Fatalf("order = %v", order)
		}
		mu.Unlock()
	})

	t.Run("releases the slot when the task throws", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		err := gate.Run([]string{"src/a.ts"}, func() error { return context.DeadlineExceeded }, ctx)
		if err == nil {
			t.Fatal("expected error")
		}
		order := []string{}
		if err := gate.Run([]string{"src/a.ts"}, func() error {
			order = append(order, "after")
			return nil
		}, ctx); err != nil {
			t.Fatal(err)
		}
		if len(order) != 1 || order[0] != "after" {
			t.Fatalf("order = %v", order)
		}
	})

	t.Run("stops waiting after the timeout and proceeds anyway", func(t *testing.T) {
		gate := specs.NewExecutionGate(20)
		var mu sync.Mutex
		records := []string{}
		gate.OnBarrier(func(record specs.BarrierRecord) {
			mu.Lock()
			records = append(records, record.Key+":"+record.Outcome)
			mu.Unlock()
		})
		release := make(chan struct{})
		started := make(chan struct{})
		aDone := make(chan struct{})
		go func() {
			_ = gate.Run([]string{"src/a.ts"}, func() error {
				close(started)
				<-release
				return nil
			}, ctx)
			close(aDone)
		}()
		<-started
		startTime := time.Now()
		if err := gate.Run([]string{"src/a.ts"}, func() error {
			mu.Lock()
			records = append(records, "second-ran")
			mu.Unlock()
			return nil
		}, ctx); err != nil {
			t.Fatal(err)
		}
		elapsed := time.Since(startTime)
		mu.Lock()
		joined := ""
		for _, record := range records {
			joined += record + "\n"
		}
		mu.Unlock()
		if !containsLine(joined, "src/a.ts:timeout") || !containsLine(joined, "second-ran") {
			t.Fatalf("records = %v", records)
		}
		if elapsed >= time.Second {
			t.Fatalf("elapsed = %v, want < 1s", elapsed)
		}
		close(release)
		<-aDone
	})

	t.Run("does not serialize across separate keys after everything drains", func(t *testing.T) {
		gate := specs.NewExecutionGate(0)
		if err := gate.Run([]string{"src/a.ts"}, func() error { return nil }, ctx); err != nil {
			t.Fatal(err)
		}
		order := []string{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, label := range []string{"a", "b"} {
			wg.Add(1)
			go func(label string) {
				defer wg.Done()
				_ = gate.Run([]string{"src/a.ts"}, func() error {
					mu.Lock()
					order = append(order, label)
					mu.Unlock()
					return nil
				}, ctx)
			}(label)
		}
		wg.Wait()
		if len(order) != 2 {
			t.Fatalf("order = %v", order)
		}
	})
}

func containsLine(text, want string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			if text[:i] == want {
				return true
			}
			text = text[i+1:]
			i = -1
		}
	}
	return text == want
}
