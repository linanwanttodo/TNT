// /manual: show the engineering manual root index, or ask the model to consult
// the manual for a topic through the Manual tool.
package handlers

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/manual"
)

// HandleManual 处理 /manual [query...]。
func HandleManual(args []string) SlashCommandResult {
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		return SlashCommandResult{Output: manual.Lookup("", "", manual.DefaultLimit), LocalOnly: true}
	}
	prompt := fmt.Sprintf("Consult the built-in TNT engineering manual for: %s\nCall the Manual tool with query %q, read the matching page with Read, then answer or act using its guidance. If no page matches, say so and continue with normal investigation.", query, query)
	return SlashCommandResult{NewInput: prompt}
}
