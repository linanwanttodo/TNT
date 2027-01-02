package ui

import (
	"fmt"
	"strings"
	"testing"

	cliservices "github.com/linanwanttodo/TNT/internal/cli/services"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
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

func benchChatWithFileIndex(b *testing.B, files int) *TUIChat {
	b.Helper()
	paths := make([]string, files)
	for i := range paths {
		paths[i] = fmt.Sprintf("internal/pkg%02d/file%05d.go", i%50, i)
	}
	previous := cliservices.Services.FileIndex
	service := coreservices.NewFileIndexService()
	items := make([]coreservices.FileItem, 0, len(paths))
	for _, path := range paths {
		items = append(items, coreservices.FileItem{Path: path, DisplayName: path})
	}
	service.SetCurrentState(coreservices.FileIndexServiceState{Files: items})
	cliservices.Services.FileIndex = service
	b.Cleanup(func() { cliservices.Services.FileIndex = previous })
	chat := t18Chat("")
	chat.ShowIntroMessage = false
	return chat
}

func BenchmarkFileSuggestionTyping20kFiles(b *testing.B) {
	chat := benchChatWithFileIndex(b, 20000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		chat.setInput("@file")
		_ = chat.atSuggestions()
		_ = chat.View()
	}
}
