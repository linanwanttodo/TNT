// `tnt config` 子命令：读写统一设置（internal/core/settings），输出当前值与胜出来源。
// 用法：tnt config list|get <key>|set <key> <value>|unset <key> [--layer user|project|local] [--json]
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func cliFormatError(format string, args ...any) error {
	return fmt.Errorf("%s", fmt.Sprintf(format, args...))
}

type configCLIOptions struct {
	action string
	args   []string
	layer  string
	json   bool
	quiet  bool
	help   bool
}

func parseConfigCLIArgs(args []string) (configCLIOptions, error) {
	opts := configCLIOptions{layer: "user"}
	positional := []string{}
	stopFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !stopFlags && arg == "--" {
			stopFlags = true
			continue
		}
		if !stopFlags {
			switch {
			case arg == "--json":
				opts.json = true
				continue
			case arg == "--help" || arg == "-h":
				opts.help = true
				continue
			case arg == "--layer":
				if i+1 >= len(args) {
					return opts, cliFormatError("%s", i18n.T("configCli.optionLayerMissing", nil))
				}
				i++
				opts.layer = args[i]
				continue
			case strings.HasPrefix(arg, "--layer="):
				opts.layer = strings.TrimPrefix(arg, "--layer=")
				continue
			case arg == "--project":
				opts.layer = "project"
				continue
			case arg == "--user":
				opts.layer = "user"
				continue
			case arg == "--local":
				opts.layer = "local"
				continue
			case strings.HasPrefix(arg, "-"):
				return opts, cliFormatError("%s", i18n.T("configCli.unknownOption", map[string]any{"option": arg}))
			}
		}
		positional = append(positional, arg)
	}
	if opts.layer != "user" && opts.layer != "project" && opts.layer != "local" {
		return opts, cliFormatError("%s", i18n.T("configCli.invalidLayer", map[string]any{"value": opts.layer}))
	}
	if len(positional) > 0 {
		opts.action = positional[0]
		opts.args = positional[1:]
	}
	return opts, nil
}

func configSettingSourceKey(loaded settings.SettingsLoadResult, key string) (scope, kind, path string) {
	if info, ok := loaded.Sources[key]; ok && info.Scope != "" {
		return string(info.Scope), string(info.Kind), info.Path
	}
	prefix := key + "."
	best := ""
	for candidate, info := range loaded.Sources {
		if strings.HasPrefix(candidate, prefix) && info.Scope != "" && (best == "" || candidate < best) {
			best = candidate
			scope, kind, path = string(info.Scope), string(info.Kind), info.Path
		}
	}
	return scope, kind, path
}

func configCommonField(key string) *settings.CommonSettingField {
	for i := range settings.COMMON_SETTING_FIELDS {
		if settings.COMMON_SETTING_FIELDS[i].Key == key {
			return &settings.COMMON_SETTING_FIELDS[i]
		}
	}
	return nil
}

func parseConfigCLIValue(field *settings.CommonSettingField, raw string) (any, error) {
	if field == nil {
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return raw, nil
		}
		if value == nil {
			return nil, cliFormatError("%s", i18n.T("configCli.valueNull", nil))
		}
		return value, nil
	}
	switch field.Type {
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "on", "yes", "1":
			return true, nil
		case "false", "off", "no", "0":
			return false, nil
		}
		return nil, cliFormatError("%s", i18n.T("configCli.expectBoolean", map[string]any{"key": field.Key, "value": raw}))
	case "number":
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, cliFormatError("%s", i18n.T("configCli.expectNumber", map[string]any{"key": field.Key, "value": raw}))
		}
		if field.Key == "context.contextWindow" {
			if problem := settings.ContextWindowValueError(value); problem != "" {
				return nil, cliFormatError("%s %s", field.Key, problem)
			}
		}
		if field.Min != nil && value < *field.Min {
			return nil, cliFormatError("%s", i18n.T("configCli.atLeast", map[string]any{"key": field.Key, "min": *field.Min, "value": value}))
		}
		if field.Max != nil && value > *field.Max {
			return nil, cliFormatError("%s", i18n.T("configCli.atMost", map[string]any{"key": field.Key, "max": *field.Max, "value": value}))
		}
		return value, nil
	case "enum":
		for _, option := range field.Options {
			if option == raw {
				return raw, nil
			}
		}
		return nil, cliFormatError("%s", i18n.T("configCli.expectEnum", map[string]any{"key": field.Key, "options": strings.Join(field.Options, "|"), "value": raw}))
	default:
		return raw, nil
	}
}

func writeConfigCLIJSON(stdout io.Writer, value any) int {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(payload))
	return 0
}

func configCLILoadService(cwd string) settings.SettingsLoadResult {
	service := settings.NewSettingsService(settings.SettingsServiceOptions{
		GlobalDir:        util.Env.ContinueHome(),
		Cwd:              cwd,
		IsProjectTrusted: func(candidate string) bool { return coreconfig.IsProjectTrusted(candidate) },
	})
	return service.Load()
}

func configCLIList(opts configCLIOptions, cwd string, stdout io.Writer) int {
	loaded := configCLILoadService(cwd)
	type listItem struct {
		Key    string `json:"key"`
		Value  any    `json:"value"`
		Source string `json:"source"`
		Scope  string `json:"scope,omitempty"`
		Kind   string `json:"kind,omitempty"`
		Path   string `json:"path,omitempty"`
	}
	items := make([]listItem, 0, len(settings.COMMON_SETTING_FIELDS))
	for _, field := range settings.COMMON_SETTING_FIELDS {
		value := settings.SettingsValueAt(loaded.Settings, field.Key)
		if value == nil && field.HasDefault {
			value = field.DefaultValue
		}
		value = settings.RedactSettingValueForDisplay(field.Key, value)
		scope, kind, path := configSettingSourceKey(loaded, field.Key)
		source := scope
		if source == "" {
			source = "default"
		}
		if opts.quiet {
			_, _ = fmt.Fprintln(stdout, field.Key)
			continue
		}
		if opts.json {
			items = append(items, listItem{Key: field.Key, Value: value, Source: source, Scope: scope, Kind: kind, Path: path})
			continue
		}
		_, _ = fmt.Fprintf(stdout, "%s = %s  [%s]  %s\n", field.Key, settings.FormatSettingValue(value), source, field.Label)
	}
	if opts.json {
		return writeConfigCLIJSON(stdout, map[string]any{"items": items})
	}
	return 0
}

func configCLIGet(opts configCLIOptions, cwd string, stdout io.Writer) int {
	if len(opts.args) == 0 || strings.TrimSpace(opts.args[0]) == "" {
		_, _ = fmt.Fprintln(stdout, i18n.T("configCli.usageGet", nil))
		return 2
	}
	key := opts.args[0]
	loaded := configCLILoadService(cwd)
	field := configCommonField(key)
	value := settings.SettingsValueAt(loaded.Settings, key)
	if value == nil && field != nil && field.HasDefault {
		value = field.DefaultValue
	}
	value = settings.RedactSettingValueForDisplay(key, value)
	scope, kind, path := configSettingSourceKey(loaded, key)
	source := scope
	if source == "" {
		source = "default"
	}
	if opts.json {
		return writeConfigCLIJSON(stdout, map[string]any{
			"key": key, "value": value, "source": source, "scope": scope, "kind": kind, "path": path,
		})
	}
	_, _ = fmt.Fprintf(stdout, "%s = %s  [%s]\n", key, settings.FormatSettingValue(value), source)
	return 0
}

func configCLISet(opts configCLIOptions, cwd string, stdout, stderr io.Writer) int {
	if len(opts.args) < 2 {
		_, _ = fmt.Fprintln(stderr, i18n.T("configCli.usageSet", nil))
		return 2
	}
	key := opts.args[0]
	raw := strings.TrimSpace(strings.Join(opts.args[1:], " "))
	if key == "" || raw == "" {
		_, _ = fmt.Fprintln(stderr, i18n.T("configCli.usageSet", nil))
		return 2
	}
	value, err := parseConfigCLIValue(configCommonField(key), raw)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 2
	}
	if err := coreconfig.WriteSettingValue(key, value, opts.layer, cwd); err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if opts.json {
		return writeConfigCLIJSON(stdout, map[string]any{"key": key, "value": value, "layer": opts.layer})
	}
	_, _ = fmt.Fprintf(stdout, "%s = %s  [%s]\n", key, settings.FormatSettingValue(value), opts.layer)
	return 0
}

func configCLIUnset(opts configCLIOptions, cwd string, stdout, stderr io.Writer) int {
	if len(opts.args) == 0 || strings.TrimSpace(opts.args[0]) == "" {
		_, _ = fmt.Fprintln(stderr, i18n.T("configCli.usageUnset", nil))
		return 2
	}
	key := opts.args[0]
	loaded := configCLILoadService(cwd)
	removed := settings.SettingsValueAt(loaded.Settings, key) != nil
	if err := coreconfig.WriteSettingValue(key, nil, opts.layer, cwd); err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	if opts.json {
		return writeConfigCLIJSON(stdout, map[string]any{"key": key, "layer": opts.layer, "removed": removed})
	}
	if removed {
		_, _ = fmt.Fprintln(stdout, i18n.T("configCli.removed", map[string]any{"key": key, "layer": opts.layer}))
	} else {
		_, _ = fmt.Fprintln(stdout, i18n.T("configCli.notSet", map[string]any{"key": key, "layer": opts.layer}))
	}
	return 0
}

// RunConfigCLI 是 `tnt config` 子命令入口。
func RunConfigCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	opts, err := parseConfigCLIArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		output.Hintf(stderr, i18n.T("configCli.helpHint", map[string]any{"hash": "#"}))
		return 2
	}
	if outFlags.Effective() == output.JSON {
		opts.json = true
	}
	if outFlags.Quiet {
		opts.quiet = true
	}
	if opts.help {
		_, _ = fmt.Fprint(stdout, i18n.T("configCli.usage", nil))
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return 1
	}
	switch opts.action {
	case "list", "ls":
		return configCLIList(opts, cwd, stdout)
	case "get":
		return configCLIGet(opts, cwd, stdout)
	case "set":
		return configCLISet(opts, cwd, stdout, stderr)
	case "unset":
		return configCLIUnset(opts, cwd, stdout, stderr)
	case "help":
		_, _ = fmt.Fprint(stdout, i18n.T("configCli.usage", nil))
		return 0
	case "":
		_, _ = fmt.Fprint(stderr, i18n.T("configCli.usage", nil))
		return 2
	default:
		_, _ = fmt.Fprintln(stderr, i18n.T("configCli.unknownAction", map[string]any{"action": opts.action}))
		_, _ = fmt.Fprint(stderr, i18n.T("configCli.usage", nil))
		return 2
	}
}
