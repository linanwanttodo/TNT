// GeneratorReuseManager 行为测试（翻译自 core/autocomplete/generation/GeneratorReuseManager.vitest.ts）。
//
// 来源：core/autocomplete/generation/GeneratorReuseManager.vitest.ts
package generation

import (
	"context"
	"errors"
	"iter"
	"reflect"
	"testing"
	"time"
)

// createMockGenerator 返回一个可统计调用次数的生成器工厂；delay 在每个分片产出之后等待。
func createMockGenerator(data []string, delay time.Duration) (func(context.Context) iter.Seq[string], *int) {
	calls := 0
	factory := func(context.Context) iter.Seq[string] {
		calls++
		return func(yield func(string) bool) {
			for _, chunk := range data {
				if !yield(chunk) {
					return
				}
				if delay > 0 {
					time.Sleep(delay)
				}
			}
		}
	}
	return factory, &calls
}

func TestGeneratorReuseManagerCreatesNewGeneratorWhenNoCurrent(t *testing.T) {
	data := []string{"hello ", "world"}
	newGenerator, calls := createMockGenerator(data, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	output := collectSeq(mgr.GetGenerator("", newGenerator, true))

	if !reflect.DeepEqual(output, data) {
		t.Fatalf("output = %v, want %v", output, data)
	}
	if *calls != 1 {
		t.Fatalf("newGenerator called %d times, want 1", *calls)
	}
}

func TestGeneratorReuseManagerReusesGeneratorWhenPrefixMatchesPendingCompletion(t *testing.T) {
	newGenerator, calls := createMockGenerator([]string{"llo ", "world"}, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	output1 := collectSeq(mgr.GetGenerator("he", newGenerator, true))
	if !reflect.DeepEqual(output1, []string{"llo ", "world"}) {
		t.Fatalf("output1 = %v, want [llo  world]", output1)
	}

	output2 := collectSeq(mgr.GetGenerator("hello ", newGenerator, true))
	if !reflect.DeepEqual(output2, []string{"world"}) {
		t.Fatalf("output2 = %v, want [world]", output2)
	}
	if *calls != 1 {
		t.Fatalf("newGenerator called %d times, want 1", *calls)
	}
}

func TestGeneratorReuseManagerCreatesNewGeneratorWhenPrefixDoesNotMatch(t *testing.T) {
	data := []string{"goodbye ", "world"}
	newGenerator, calls := createMockGenerator(data, 0)
	mgr := NewGeneratorReuseManager(func(error) {})
	mgr.PendingGeneratorPrefix = "hello "
	mgr.PendingCompletion = "world"

	output := collectSeq(mgr.GetGenerator("good", newGenerator, true))

	if !reflect.DeepEqual(output, data) {
		t.Fatalf("output = %v, want %v", output, data)
	}
	if *calls != 1 {
		t.Fatalf("newGenerator called %d times, want 1", *calls)
	}
}

func TestGeneratorReuseManagerStopsAtNewlineWhenMultilineFalse(t *testing.T) {
	data := []string{"first line\n", "second line"}
	newGenerator, _ := createMockGenerator(data, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	output := collectSeq(mgr.GetGenerator("", newGenerator, false))

	if !reflect.DeepEqual(output, []string{"first line"}) {
		t.Fatalf("output = %v, want [first line]", output)
	}
}

func TestGeneratorReuseManagerDoesNotStopAtNewlineWhenMultilineTrue(t *testing.T) {
	data := []string{"first line\n", "second line"}
	newGenerator, _ := createMockGenerator(data, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	output := collectSeq(mgr.GetGenerator("", newGenerator, true))

	if !reflect.DeepEqual(output, data) {
		t.Fatalf("output = %v, want %v", output, data)
	}
}

func TestGeneratorReuseManagerCancelsPreviousGeneratorWhenCreatingNewOne(t *testing.T) {
	data1 := []string{"data from generator 1", "not generated"}
	data2 := []string{"data from generator 2"}

	newGenerator1, _ := createMockGenerator(data1, 200*time.Millisecond)
	newGenerator2, _ := createMockGenerator(data2, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	var output1 []string
	for chunk := range mgr.GetGenerator("prefix1", newGenerator1, true) {
		output1 = append(output1, chunk)
		mgr.CurrentGenerator.Cancel()
	}
	if len(output1) != 1 || output1[0] != data1[0] {
		t.Fatalf("output1 = %v, want [%q]", output1, data1[0])
	}

	output2 := collectSeq(mgr.GetGenerator("prefix2", newGenerator2, true))
	if !reflect.DeepEqual(output2, data2) {
		t.Fatalf("output2 = %v, want %v", output2, data2)
	}
}

func TestGeneratorReuseManagerCallsOnErrorWhenGeneratorThrows(t *testing.T) {
	wantErr := errors.New("Generator error")
	newGenerator := func(context.Context) iter.Seq[string] {
		return func(func(string) bool) {
			panic(wantErr)
		}
	}

	errCh := make(chan error, 1)
	mgr := NewGeneratorReuseManager(func(err error) { errCh <- err })

	output := collectSeq(mgr.GetGenerator("", newGenerator, true))
	if len(output) != 0 {
		t.Fatalf("output = %v, want empty", output)
	}
	select {
	case err := <-errCh:
		if err == nil || err.Error() != "Generator error" {
			t.Fatalf("onError got %v, want %q", err, "Generator error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onError was not called")
	}
}

func TestGeneratorReuseManagerHandlesBackspaceByCreatingNewGenerator(t *testing.T) {
	data := []string{"hello world"}
	newGenerator1, calls1 := createMockGenerator(data, 0)
	newGenerator2, calls2 := createMockGenerator(data, 0)
	mgr := NewGeneratorReuseManager(func(error) {})

	_ = collectSeq(mgr.GetGenerator("hello world", newGenerator1, true))
	_ = collectSeq(mgr.GetGenerator("hello worl", newGenerator2, true))

	if *calls1 != 1 || *calls2 != 1 {
		t.Fatalf("calls = (%d, %d), want (1, 1)", *calls1, *calls2)
	}
}
