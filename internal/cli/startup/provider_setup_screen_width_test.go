package startup

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestProviderSetupInputBoxKeepsFixedWidth(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	screen := NewProviderSetupScreen(ProviderSetupScreenOptions{Embedded: true})
	screen.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	screen.step = StepBaseURL
	emptyBox := inputBoxWidths(screen.View().Content)
	if len(emptyBox) == 0 {
		t.Fatalf("no input box rendered:\n%s", screen.View().Content)
	}
	screen.Update(tea.KeyPressMsg{Text: "https://gateway.example.com/v1"})
	filledBox := inputBoxWidths(screen.View().Content)
	if len(filledBox) != len(emptyBox) {
		t.Fatalf("box line count changed: %v vs %v", emptyBox, filledBox)
	}
	for i := range emptyBox {
		if emptyBox[i] != filledBox[i] {
			t.Fatalf("input box width changed after typing: %v vs %v", emptyBox, filledBox)
		}
	}
}

func inputBoxWidths(frame string) []int {
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if i == 0 {
			continue
		}
		plain := xansi.Strip(line)
		if strings.HasPrefix(strings.TrimSpace(plain), "╭") && strings.HasSuffix(strings.TrimSpace(plain), "╮") {
			if i+1 >= len(lines) {
				return nil
			}
			mid := xansi.Strip(lines[i+1])
			if !strings.Contains(mid, "│") {
				return nil
			}
			return []int{xansi.StringWidth(plain), xansi.StringWidth(mid)}
		}
	}
	return nil
}

func TestProviderSetupInputBoxFillsInnerWidth(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	screen := NewProviderSetupScreen(ProviderSetupScreenOptions{Embedded: true})
	screen.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	screen.step = StepBaseURL
	widths := inputBoxWidths(screen.View().Content)
	if len(widths) == 0 || widths[0] != 100 {
		t.Fatalf("input box width = %v, want 100 (content width)", widths)
	}
}

func TestProviderSetupPastesWithCtrlVAndPasteMsg(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
	previousClipboard := providerReadClipboardText
	providerReadClipboardText = func() (string, bool) { return "sk-pasted-key\n", true }
	t.Cleanup(func() { providerReadClipboardText = previousClipboard })

	screen := NewProviderSetupScreen(ProviderSetupScreenOptions{Embedded: true})
	screen.step = StepAPIKey
	screen.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if screen.apiKey != "sk-pasted-key " {
		t.Fatalf("apiKey after Ctrl+V = %q", screen.apiKey)
	}
	screen.Update(tea.PasteMsg{Content: "more"})
	if screen.apiKey != "sk-pasted-key more" {
		t.Fatalf("apiKey after PasteMsg = %q", screen.apiKey)
	}
}

func TestProviderSetupStandaloneBoxFillsTerminal(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	screen := NewProviderSetupScreen(ProviderSetupScreenOptions{})
	screen.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	screen.step = StepAPIKey
	lines := strings.Split(screen.View().Content, "\n")
	if len(lines) != 40 {
		t.Fatalf("standalone frame lines = %d, want 40", len(lines))
	}
	if width := xansi.StringWidth(lines[0]); width != 120 {
		t.Fatalf("standalone frame width = %d, want 120", width)
	}
}
