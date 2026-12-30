// /language 处理器：列出可用 locale 并切换界面语言。
//
// 来源：extensions/cli/src/ui/commands/handlers/language.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// HandleLanguage 处理 /language [locale|标签|前缀]。
func HandleLanguage(args []string) SlashCommandResult {
	current := i18n.GetLocale()

	if len(args) == 0 {
		lines := make([]string, 0, len(i18n.Locales))
		locales := make([]string, 0, len(i18n.Locales))
		for _, locale := range i18n.Locales {
			marker := " "
			if locale == current {
				marker = cmdCyan("*")
			}
			lines = append(lines, marker+" "+i18n.LocaleLabels[locale]+" ("+string(locale)+")")
			locales = append(locales, string(locale))
		}
		out := []string{
			cmdBold(i18n.T("language.title", nil)),
			"",
		}
		out = append(out, lines...)
		out = append(out,
			"",
			cmdDim(i18n.T("language.usage", map[string]any{"locales": strings.Join(locales, "|")})),
		)
		return SlashCommandResult{Output: strings.Join(out, "\n")}
	}

	raw := ""
	if len(args) > 0 {
		raw = args[0]
	}
	requested := strings.ToLower(strings.TrimSpace(raw))
	var matched i18n.Locale
	found := false
	for _, locale := range i18n.Locales {
		label := strings.ToLower(i18n.LocaleLabels[locale])
		if strings.ToLower(string(locale)) == requested ||
			label == requested ||
			(len(requested) >= 2 && strings.HasPrefix(strings.ToLower(string(locale)), requested)) {
			matched = locale
			found = true
			break
		}
	}

	if !found {
		return SlashCommandResult{
			Output: cmdRed(i18n.T("language.unknown", map[string]any{
				"value":   raw,
				"locales": strings.Join(localeStrings(), ", "),
			})),
		}
	}

	i18n.SetLocale(matched)
	return SlashCommandResult{
		Output: cmdGreen(i18n.T("language.changed", map[string]any{"locale": string(matched)})),
	}
}

func localeStrings() []string {
	out := make([]string, 0, len(i18n.Locales))
	for _, locale := range i18n.Locales {
		out = append(out, string(locale))
	}
	return out
}
