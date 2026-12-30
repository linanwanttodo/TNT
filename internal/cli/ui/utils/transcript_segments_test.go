// transcript 分段测试。
// 来源：extensions/cli/src/ui/utils/transcriptSegments.test.ts
package utils

import (
	"reflect"
	"testing"
)

func TestSplitTranscriptSegments(t *testing.T) {
	items := []string{"a", "b", "c"}

	t.Run("keeps the trailing item live while an answer streams", func(t *testing.T) {
		got := SplitTranscriptSegments(items, 1)
		want := TranscriptSegments[string]{Settled: []string{"a", "b"}, Live: []string{"c"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("settles the whole transcript once nothing is changing", func(t *testing.T) {
		got := SplitTranscriptSegments(items, 0)
		want := TranscriptSegments[string]{Settled: []string{"a", "b", "c"}, Live: []string{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("never lets the live window swallow the transcript", func(t *testing.T) {
		got := SplitTranscriptSegments(items, 9)
		want := TranscriptSegments[string]{Settled: []string{}, Live: []string{"a", "b", "c"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("treats a negative window as settled", func(t *testing.T) {
		got := SplitTranscriptSegments(items, -2)
		want := TranscriptSegments[string]{Settled: []string{"a", "b", "c"}, Live: []string{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("reports nothing to print for an empty transcript", func(t *testing.T) {
		got := SplitTranscriptSegments([]string{}, 1)
		want := TranscriptSegments[string]{Settled: []string{}, Live: []string{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("preserves order across the split", func(t *testing.T) {
		got := SplitTranscriptSegments(items, 2)
		combined := append(append([]string{}, got.Settled...), got.Live...)
		if !reflect.DeepEqual(combined, items) {
			t.Fatalf("combined = %v, want %v", combined, items)
		}
	})
}
