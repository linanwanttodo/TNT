package handlers

import (
	"strings"
	"testing"
)

func TestHandleManual(t *testing.T) {
	index := HandleManual(nil)
	if !index.LocalOnly || strings.TrimSpace(index.Output) == "" {
		t.Fatalf("bare /manual = %+v", index)
	}
	ask := HandleManual([]string{"git", "lost", "commit"})
	if ask.NewInput == "" || !strings.Contains(ask.NewInput, "Manual tool") || !strings.Contains(ask.NewInput, "git lost commit") {
		t.Fatalf("/manual query = %+v", ask)
	}
}
