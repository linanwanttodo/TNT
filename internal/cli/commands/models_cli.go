// `tnt models`：列出已配置的模型、默认选择与密钥是否就绪，支持 --json。
// 只展示脱敏后的元数据，不输出 API key 值。
package commands

import (
	"fmt"
	"io"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

const modelsCLIUsage = `Usage: tnt models [options]

Options:
  --json                     Emit machine-readable JSON
  -q, --quiet                Print only model names
  -h, --help                 Show this help

Examples:
  tnt models -q
  tnt models --json
`

type cliModelEntry struct {
	Name          string   `json:"name"`
	Provider      string   `json:"provider,omitempty"`
	Model         string   `json:"model,omitempty"`
	Roles         []string `json:"roles,omitempty"`
	ContextLength any      `json:"contextLength,omitempty"`
	APIBase       string   `json:"apiBase,omitempty"`
	APIKeySet     bool     `json:"apiKeySet"`
}

type cliModelsDocument struct {
	Selected string          `json:"selected,omitempty"`
	Models   []cliModelEntry `json:"models"`
}

func stringFieldOf(entry map[string]any, key string) string {
	if text, ok := entry[key].(string); ok {
		return text
	}
	return ""
}

func stringListOf(entry map[string]any, key string) []string {
	raw, ok := entry[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok && text != "" {
			out = append(out, text)
		}
	}
	return out
}

func collectConfiguredModels() cliModelsDocument {
	settings := coreconfig.LoadSettings("")
	doc := cliModelsDocument{Models: []cliModelEntry{}}
	if selected := coreconfig.ReadSelectedModelName(); selected != nil {
		doc.Selected = *selected
	}
	rawModels, _ := settings["models"].([]any)
	for _, item := range rawModels {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := stringFieldOf(entry, "name")
		if name == "" {
			continue
		}
		doc.Models = append(doc.Models, cliModelEntry{
			Name:          name,
			Provider:      stringFieldOf(entry, "provider"),
			Model:         stringFieldOf(entry, "model"),
			Roles:         stringListOf(entry, "roles"),
			ContextLength: entry["contextLength"],
			APIBase:       stringFieldOf(entry, "apiBase"),
			APIKeySet:     strings.TrimSpace(stringFieldOf(entry, "apiKey")) != "",
		})
	}
	return doc
}

// RunModelsCLI 是 models 子命令入口。
func RunModelsCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	jsonOut := outFlags.Effective() == output.JSON
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		case "--help", "-h":
			_, _ = fmt.Fprint(stdout, modelsCLIUsage)
			return 0
		default:
			if strings.HasPrefix(arg, "-") {
				_, _ = fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
				return 2
			}
		}
	}
	doc := collectConfiguredModels()
	if outFlags.Quiet {
		for _, model := range doc.Models {
			_, _ = fmt.Fprintln(stdout, model.Name)
		}
		return 0
	}
	if jsonOut {
		return writeDebugJSON(stdout, doc)
	}
	if len(doc.Models) == 0 {
		_, _ = fmt.Fprintln(stdout, "No models configured.")
		return 0
	}
	for _, model := range doc.Models {
		label := model.Provider
		if model.Model != "" {
			if label != "" {
				label += "/"
			}
			label += model.Model
		}
		marker := " "
		if model.Name == doc.Selected {
			marker = "*"
		}
		line := fmt.Sprintf("%s %s", marker, model.Name)
		if label != "" {
			line += "  " + label
		}
		if len(model.Roles) > 0 {
			line += "  [" + strings.Join(model.Roles, ",") + "]"
		}
		if !model.APIKeySet {
			line += "  (no apiKey)"
		}
		_, _ = fmt.Fprintln(stdout, line)
	}
	return 0
}
