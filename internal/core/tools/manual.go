// Manual tool: searches the bundled engineering manual by symptom or topic and
// returns matching page paths so the model can read the right page first.
package tools

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/manual"
)

const manualDescription = `Search TNT's built-in engineering manual for git, Docker, SSH, JDK, Linux/macOS/Windows, Node, Python, Go, Maven/Gradle, IDEs, networking, databases, deployment, operations, engineering practice or troubleshooting. Call before answering such questions or diagnosing errors; pass the symptom, error text, command or topic. Returns up to 5 matching page paths with short excerpts; read the chosen page with Read before acting. Empty query returns the root index; domain returns that domain's INDEX.md. If nothing matches, continue normal investigation.`

// ManualTool is always attached in the core tool tier so the model can find
// manual pages without first discovering another tool.
var ManualTool = Tool{
	Name:          "Manual",
	DisplayName:   "Manual",
	Description:   manualDescription,
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"query": {
				Type:        "string",
				Description: "Symptom, error text, command or topic; empty returns the root index.",
			},
			"domain": {
				Type:        "string",
				Description: "Optional domain filter (e.g. git, docker, node, python, go, deploy); empty query returns its INDEX.md.",
			},
		},
	},
	Run: func(args map[string]any, _ *ToolRunContext) (ToolRunResult, error) {
		query, _ := args["query"].(string)
		domain, _ := args["domain"].(string)
		return manual.Lookup(strings.TrimSpace(query), strings.TrimSpace(domain), manual.DefaultLimit), nil
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		query, _ := args["query"].(string)
		domain, _ := args["domain"].(string)
		content := "Searching engineering manual"
		if trimmed := strings.TrimSpace(query); trimmed != "" {
			content += ": " + trimmed
		}
		if trimmed := strings.TrimSpace(domain); trimmed != "" {
			content = fmt.Sprintf("Searching engineering manual (%s)", trimmed)
			if strings.TrimSpace(query) != "" {
				content += ": " + strings.TrimSpace(query)
			}
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	},
}
