package ui

import (
	"strings"
	"testing"
)

func benchChatWithPrompt(b *testing.B, lines, lineLen int) *TUIChat {
	b.Helper()
	chat := t18Chat("")
	rows := make([]string, lines)
	for i := range rows {
		rows[i] = strings.Repeat("a", lineLen)
	}
	chat.ShowIntroMessage = false
	chat.setInput(strings.Join(rows, "\n"))
	return chat
}

func BenchmarkComposerView1000Lines(b *testing.B) {
	chat := benchChatWithPrompt(b, 1000, 10)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = chat.View()
	}
}

func BenchmarkComposerTyping1000Lines(b *testing.B) {
	chat := benchChatWithPrompt(b, 1000, 10)
	key := lo18Key{Input: "x"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		chat.HandleKey("x", key)
		_ = chat.View()
	}
}

func BenchmarkComposerCursorMove1000Lines(b *testing.B) {
	chat := benchChatWithPrompt(b, 1000, 10)
	key := lo18Key{LeftArrow: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		chat.HandleKey("", key)
		_ = chat.View()
	}
}

func BenchmarkComposerView1000LongLines(b *testing.B) {
	chat := benchChatWithPrompt(b, 1000, 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = chat.View()
	}
}
