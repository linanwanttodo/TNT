// `tnt debug`：排障用的只读视图，列出全局路径、配置来源与可用 agent，全部支持 --json。
// 用法：tnt debug <paths|config|agents> [--json]
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/auth"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const debugCLIUsage = `Usage: tnt debug <paths|config|agents> [options]

Actions:
  paths                      List state directory paths and whether they exist
  config                     Show config files, settings layers and load errors
  agents                     List markdown agent definitions

Options:
  --json                     Emit machine-readable JSON
  -q, --quiet                Print only names
  -h, --help                 Show this help

Examples:
  tnt debug paths --json
  tnt debug config
  tnt debug agents -q
`

type debugPathEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

type debugConfigLayer struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Scope    string `json:"scope"`
	Readonly bool   `json:"readonly"`
	Exists   bool   `json:"exists"`
}

type debugConfigDoc struct {
	Cwd      string                       `json:"cwd"`
	Config   []debugPathEntry             `json:"config"`
	Layers   []debugConfigLayer           `json:"layers"`
	Settings map[string]any               `json:"settings"`
	Errors   []settings.SettingsLoadError `json:"errors"`
}

type debugAgentEntry struct {
	Name           string  `json:"name"`
	Description    string  `json:"description,omitempty"`
	Scope          string  `json:"scope"`
	Path           string  `json:"path"`
	Model          *string `json:"model,omitempty"`
	PermissionMode *string `json:"permissionMode,omitempty"`
}

func writeDebugJSON(stdout io.Writer, value any) int {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(payload))
	return 0
}

func debugPaths() []debugPathEntry {
	home := util.GlobalDir("")
	path := func(name, target string) debugPathEntry {
		_, err := os.Stat(target)
		return debugPathEntry{Name: name, Path: target, Exists: err == nil}
	}
	return []debugPathEntry{
		path("home", home),
		path("configYaml", filepath.Join(home, "config.yaml")),
		path("configJson", filepath.Join(home, "config.json")),
		path("settings", filepath.Join(home, "settings.json")),
		path("sessions", session.GetSessionDir()),
		path("sessionsTrash", session.GetSessionsTrashDir()),
		path("logs", filepath.Join(home, "logs")),
		path("trustedProjects", coreconfig.TrustedProjectsPath()),
		path("login", auth.OpenCodeLoginPath("")),
	}
}

func collectDebugConfig(cwd string) debugConfigDoc {
	loaded := configCLILoadService(cwd)
	doc := debugConfigDoc{Cwd: cwd}
	for _, entry := range debugPaths() {
		if strings.HasPrefix(entry.Name, "config") || entry.Name == "settings" {
			doc.Config = append(doc.Config, entry)
		}
	}
	doc.Layers = make([]debugConfigLayer, 0, len(loaded.LayerInfos))
	for _, info := range loaded.LayerInfos {
		doc.Layers = append(doc.Layers, debugConfigLayer{
			Kind:     string(info.Kind),
			Path:     info.Path,
			Scope:    string(info.Scope),
			Readonly: info.Readonly,
			Exists:   info.Exists,
		})
	}
	if loaded.Settings != nil {
		redacted, _ := settings.RedactSettingValueForDisplay("", loaded.Settings).(map[string]any)
		doc.Settings = redacted
	}
	if loaded.Errors != nil {
		doc.Errors = loaded.Errors
	}
	return doc
}

func debugAgents(cwd string) []debugAgentEntry {
	agents := subagent.LoadMarkdownAgents(cwd)
	out := make([]debugAgentEntry, 0, len(agents))
	for _, agent := range agents {
		out = append(out, debugAgentEntry{
			Name:           agent.Name,
			Description:    agent.Description,
			Scope:          agent.Scope,
			Path:           agent.Path,
			Model:          agent.Model,
			PermissionMode: agent.PermissionMode,
		})
	}
	return out
}

// RunDebugCLI 是 debug 子命令入口。
func RunDebugCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	action := ""
	jsonOut := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		case "--help", "-h":
			_, _ = fmt.Fprint(stdout, debugCLIUsage)
			return 0
		default:
			if strings.HasPrefix(arg, "-") {
				_, _ = fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
				return 2
			}
			if action == "" {
				action = arg
			}
		}
	}
	if action == "" {
		_, _ = fmt.Fprint(stderr, debugCLIUsage)
		return 2
	}
	if outFlags.Effective() == output.JSON {
		jsonOut = true
	}
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	switch action {
	case "paths":
		entries := debugPaths()
		if jsonOut {
			return writeDebugJSON(stdout, map[string]any{"paths": entries})
		}
		if outFlags.Quiet {
			for _, entry := range entries {
				_, _ = fmt.Fprintln(stdout, entry.Name)
			}
			return 0
		}
		for _, entry := range entries {
			mark := "-"
			if entry.Exists {
				mark = "+"
			}
			_, _ = fmt.Fprintf(stdout, "%s %-16s %s\n", mark, entry.Name, entry.Path)
		}
		return 0
	case "config":
		doc := collectDebugConfig(cwd)
		if jsonOut {
			return writeDebugJSON(stdout, doc)
		}
		for _, entry := range doc.Config {
			if outFlags.Quiet {
				_, _ = fmt.Fprintln(stdout, entry.Name)
				continue
			}
			mark := "-"
			if entry.Exists {
				mark = "+"
			}
			_, _ = fmt.Fprintf(stdout, "%s %-12s %s\n", mark, entry.Name, entry.Path)
		}
		if outFlags.Quiet {
			return 0
		}
		for _, layer := range doc.Layers {
			mark := "-"
			if layer.Exists {
				mark = "+"
			}
			_, _ = fmt.Fprintf(stdout, "%s %-12s %s\n", mark, layer.Kind, layer.Path)
		}
		for _, item := range doc.Errors {
			_, _ = fmt.Fprintf(stdout, "error: %s: %s\n", item.Path, item.Message)
		}
		return 0
	case "agents":
		agents := debugAgents(cwd)
		if jsonOut {
			return writeDebugJSON(stdout, map[string]any{"agents": agents})
		}
		if outFlags.Quiet {
			for _, agent := range agents {
				_, _ = fmt.Fprintln(stdout, agent.Name)
			}
			return 0
		}
		for _, agent := range agents {
			line := fmt.Sprintf("%s\t%s\t%s", agent.Name, agent.Scope, agent.Path)
			if agent.Description != "" {
				line += "\t" + agent.Description
			}
			_, _ = fmt.Fprintln(stdout, line)
		}
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown debug action '%s'\n", action)
		_, _ = fmt.Fprint(stderr, debugCLIUsage)
		return 2
	}
}
