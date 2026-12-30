// 字符流过滤器（stopAtStopTokens / stopAtStartOf）的单元测试。
//
// 来源：core/autocomplete/filtering/streamTransforms/charStream.vitest.ts
package streamtransforms

import (
	"iter"
	"strings"
	"testing"
)

func mockStream(chunks []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, chunk := range chunks {
			if !yield(chunk) {
				return
			}
		}
	}
}

func collectStrings(seq iter.Seq[string]) []string {
	var out []string
	for chunk := range seq {
		out = append(out, chunk)
	}
	return out
}

func streamToString(seq iter.Seq[string]) string {
	var b strings.Builder
	for chunk := range seq {
		b.WriteString(chunk)
	}
	return b.String()
}

// splitKeepSpaceWithPrev 复刻 TS 测试里的 sampleCode.split(/(?! )/g)：
// 每个非空格字符开始一个新块，空格附在前一块末尾。
func splitKeepSpaceWithPrev(s string) []string {
	var chunks []string
	var cur strings.Builder
	for _, r := range s {
		if r != ' ' && cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	return chunks
}

func TestStopAtStopTokens(t *testing.T) {
	t.Run("should yield characters until a stop token is encountered", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello", " world", "! Stop", "here"}), []string{"Stop"})
		if got := strings.Join(collectStrings(result), ""); got != "Hello world! " {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle multiple stop tokens", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"This", " is a ", "test. END", " of stream"}), []string{"END", "STOP", "HALT"})
		if got := streamToString(result); got != "This is a test. " {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle stop tokens split across chunks", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello", " wo", "r", "ld! ST", "OP now"}), []string{"STOP"})
		if got := strings.Join(collectStrings(result), ""); got != "Hello world! " {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should yield all characters if no stop token is encountered", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"This", " is ", "a complete", " stream"}), []string{"END"})
		if got := streamToString(result); got != "This is a complete stream" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle empty chunks", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello", "", " world", "", "! STOP"}), []string{"STOP"})
		if got := streamToString(result); got != "Hello world! " {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle stop token at the beginning of the stream", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"STOP", "Hello world"}), []string{"STOP"})
		if got := strings.Join(collectStrings(result), ""); got != "" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle stop token at the end of the stream", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello world", "STOP"}), []string{"STOP"})
		if got := streamToString(result); got != "Hello world" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle multiple stop tokens of different lengths", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"This is a ", "test with ", "multiple STOP", " tokens END"}), []string{"STOP", "END", "HALT"})
		if got := streamToString(result); got != "This is a test with multiple " {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle an empty stream", func(t *testing.T) {
		result := StopAtStopTokens(mockStream(nil), []string{"STOP"})
		if got := streamToString(result); got != "" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle an empty stop tokens array", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello", " world!"}), nil)
		if got := strings.Join(collectStrings(result), ""); got != "Hello world!" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle stop token when remaining buffer is smaller than maximum stop token length", func(t *testing.T) {
		result := StopAtStopTokens(mockStream([]string{"Hello world!STOP"}), []string{"STOP", "STOP_TOKEN_THAT_IS_LARGER_THAN_BUFFER"})
		if got := streamToString(result); got != "Hello world!" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestStopAtStartOf(t *testing.T) {
	const sampleCode = `      {
        method: "GET",
        headers: {
          "Content-Type": "application/json",
          Authorization: ` + "`Bearer ${this.workOsAccessToken}`" + `,
        },
      },
    );
    const data = await response.json();
    return data.items;
  }

  async getContextItems(
    query: string,
    extras: ContextProviderExtras,
  ): Promise<ContextItem[]> {
    const response = await extras.fetch(
      new URL(
        ` + "`/proxy/context/${this.options.id}/retrieve`" + `,
        controlPlaneEnv.CONTROL_PLANE_URL,
      ),
`

	t.Run("should stop if the start of the suffix is reached", func(t *testing.T) {
		suffix := "\n  const data = await response.json();\n  return data.items;\n}"
		result := StopAtStartOf(mockStream(splitKeepSpaceWithPrev(sampleCode)), suffix, 20)
		want := "      {\n        method: \"GET\",\n        headers: {\n          \"Content-Type\": \"application/json\",\n          Authorization: `Bearer ${this.workOsAccessToken}`,\n        },\n      },\n    );\n    "
		if got := streamToString(result); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("should stop if the start of the suffix is reached, even if the suffix has a prefix", func(t *testing.T) {
		suffix := "\n  xxxconst data = await response.json();\n  return data.items;\n}"
		result := StopAtStartOf(mockStream(splitKeepSpaceWithPrev(sampleCode)), suffix, 20)
		want := "      {\n        method: \"GET\",\n        headers: {\n          \"Content-Type\": \"application/json\",\n          Authorization: `Bearer ${this.workOsAccessToken}`,\n        },\n      },\n    );\n    "
		if got := streamToString(result); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestOnlyWhitespaceAfterEndOfLine(t *testing.T) {
	var out strings.Builder
	fullStopped := false
	seq := OnlyWhitespaceAfterEndOfLine(mockStream([]string{"abc;", "def"}), []string{";"}, func() { fullStopped = true })
	for chunk := range seq {
		out.WriteString(chunk)
	}
	if out.String() != "abc;" || !fullStopped {
		t.Fatalf("got %q stopped=%v", out.String(), fullStopped)
	}
}

func TestNoFirstCharNewline(t *testing.T) {
	if got := streamToString(NoFirstCharNewline(mockStream([]string{"\nabc"}))); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := streamToString(NoFirstCharNewline(mockStream([]string{"abc", "\ndef"}))); got != "abc\ndef" {
		t.Fatalf("got %q", got)
	}
}
