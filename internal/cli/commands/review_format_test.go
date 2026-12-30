// review --format 取值校验的 parity 测试。
// 来源：extensions/cli/src/commands/reviewFormat.test.ts
package commands

import "testing"

func reviewFormatStrPtr(value string) *string { return &value }

func TestUnsupportedReviewFormat(t *testing.T) {
	t.Run("accepts the two the renderer can produce, and no value at all", func(t *testing.T) {
		if got := UnsupportedReviewFormat(nil); got != nil {
			t.Fatalf("got = %v", *got)
		}
		if got := UnsupportedReviewFormat(reviewFormatStrPtr("text")); got != nil {
			t.Fatalf("got = %v", *got)
		}
		if got := UnsupportedReviewFormat(reviewFormatStrPtr("json")); got != nil {
			t.Fatalf("got = %v", *got)
		}
	})

	t.Run("refuses anything else instead of rendering it as text", func(t *testing.T) {
		if got := UnsupportedReviewFormat(reviewFormatStrPtr("xml")); got == nil || *got != "xml" {
			t.Fatalf("got = %v", got)
		}
		if got := UnsupportedReviewFormat(reviewFormatStrPtr("JSON")); got == nil || *got != "JSON" {
			t.Fatalf("got = %v", got)
		}
	})
}
