// DAP 适配器配置：内置适配器表、.tnt/dap.json 覆盖与按文件类型选择。
//
// 来源：core/dap/adapters.ts
//
// 适配器只按 PATH 上的命令查找，不下载任何东西。
package dap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FindExecutable 重新导出可执行文件查找（对应 TS `export { findExecutable }`）。
func FindExecutable(command string) *string {
	return util.FindExecutable(command, "", "")
}

// DapConnectMode 是适配器连接模式。
type DapConnectMode string

const (
	DapConnectModeStdio DapConnectMode = "stdio"
	DapConnectModeTCP   DapConnectMode = "tcp"
)

// DapAdapterConfig 是一个适配器的配置。
type DapAdapterConfig struct {
	Command        string         `json:"command"`
	Args           []string       `json:"args,omitempty"`
	ConnectMode    DapConnectMode `json:"connectMode,omitempty"`
	Languages      []string       `json:"languages,omitempty"`
	FileTypes      []string       `json:"fileTypes,omitempty"`
	LaunchDefaults map[string]any `json:"launchDefaults,omitempty"`
	AttachDefaults map[string]any `json:"attachDefaults,omitempty"`
	Unverified     bool           `json:"unverified,omitempty"`
}

// ResolvedDapAdapter 是补齐默认值并找到可执行路径后的适配器。
type ResolvedDapAdapter struct {
	Name            string
	Command         string
	Args            []string
	ConnectMode     DapConnectMode
	Languages       []string
	FileTypes       []string
	LaunchDefaults  map[string]any
	AttachDefaults  map[string]any
	Unverified      bool
	ResolvedCommand string
}

// DefaultDapAdapters 是随附的默认适配器表。
var DefaultDapAdapters = map[string]DapAdapterConfig{
	"debugpy": {
		Command:        "python3",
		Args:           []string{"-m", "debugpy.adapter"},
		Languages:      []string{"python"},
		FileTypes:      []string{".py"},
		LaunchDefaults: map[string]any{"justMyCode": true},
	},
	"dlv": {
		Command:        "dlv",
		Args:           []string{"dap", "--listen=127.0.0.1:${port}"},
		ConnectMode:    DapConnectModeTCP,
		Languages:      []string{"go"},
		FileTypes:      []string{".go"},
		LaunchDefaults: map[string]any{"mode": "debug"},
	},
	"gdb": {
		Command:    "gdb",
		Args:       []string{"--interpreter=dap", "--quiet"},
		Languages:  []string{"c", "cpp", "rust"},
		FileTypes:  []string{".c", ".cc", ".cpp", ".h", ".hpp", ".rs"},
		Unverified: true,
	},
	"lldb-dap": {
		Command:    "lldb-dap",
		Languages:  []string{"c", "cpp", "rust", "swift"},
		FileTypes:  []string{".c", ".cc", ".cpp", ".h", ".hpp", ".rs", ".swift"},
		Unverified: true,
	},
}

var defaultAdapterOrder = []string{"debugpy", "dlv", "gdb", "lldb-dap"}

func stringArrayField(raw map[string]any, key string) ([]string, bool) {
	value, ok := raw[key]
	if !ok {
		return nil, false
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result, true
}

func recordField(raw map[string]any, key string) (map[string]any, bool) {
	value, ok := raw[key]
	if !ok {
		return nil, false
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	copied := make(map[string]any, len(object))
	for k, v := range object {
		copied[k] = v
	}
	return copied, true
}

func normalizeConfig(value any) (DapAdapterConfig, bool) {
	raw, ok := value.(map[string]any)
	if !ok || raw == nil {
		return DapAdapterConfig{}, false
	}
	partial := DapAdapterConfig{}
	hasAny := false

	if command, ok := raw["command"].(string); ok && len(command) > 0 {
		partial.Command = command
		hasAny = true
	}
	if args, ok := stringArrayField(raw, "args"); ok {
		partial.Args = args
		hasAny = true
	}
	if mode, ok := raw["connectMode"].(string); ok && (mode == "tcp" || mode == "stdio") {
		partial.ConnectMode = DapConnectMode(mode)
		hasAny = true
	}
	if languages, ok := stringArrayField(raw, "languages"); ok {
		partial.Languages = languages
		hasAny = true
	}
	if fileTypes, ok := stringArrayField(raw, "fileTypes"); ok {
		partial.FileTypes = fileTypes
		hasAny = true
	}
	if launchDefaults, ok := recordField(raw, "launchDefaults"); ok {
		partial.LaunchDefaults = launchDefaults
		hasAny = true
	}
	if attachDefaults, ok := recordField(raw, "attachDefaults"); ok {
		partial.AttachDefaults = attachDefaults
		hasAny = true
	}
	if !hasAny {
		return DapAdapterConfig{}, false
	}
	return partial, true
}

func readOverrides(file string) map[string]DapAdapterConfig {
	data, err := os.ReadFile(file)
	if err != nil {
		return map[string]DapAdapterConfig{}
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return map[string]DapAdapterConfig{}
	}
	root, ok := parsed.(map[string]any)
	if !ok || root == nil {
		return map[string]DapAdapterConfig{}
	}
	source := root
	if adapters, ok := root["adapters"].(map[string]any); ok {
		source = adapters
	}
	result := map[string]DapAdapterConfig{}
	for name, value := range source {
		if config, ok := normalizeConfig(value); ok {
			result[name] = config
		}
	}
	return result
}

func dapConfigFiles(cwd string) []string {
	files := []string{filepath.Join(cwd, ".tnt", "dap.json")}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		files = append([]string{filepath.Join(home, ".tnt", "dap.json")}, files...)
	}
	return files
}

func mergeAdapterConfig(base, override DapAdapterConfig) DapAdapterConfig {
	merged := base
	if override.Command != "" {
		merged.Command = override.Command
	}
	if override.Args != nil {
		merged.Args = override.Args
	}
	if override.ConnectMode != "" {
		merged.ConnectMode = override.ConnectMode
	}
	if override.Languages != nil {
		merged.Languages = override.Languages
	}
	if override.FileTypes != nil {
		merged.FileTypes = override.FileTypes
	}
	if override.LaunchDefaults != nil {
		merged.LaunchDefaults = override.LaunchDefaults
	}
	if override.AttachDefaults != nil {
		merged.AttachDefaults = override.AttachDefaults
	}
	if override.Unverified {
		merged.Unverified = true
	}
	return merged
}

// GetDapAdapterConfigs 合并默认适配器表与用户/项目覆盖配置。
func GetDapAdapterConfigs(cwd string) map[string]DapAdapterConfig {
	adapters := make(map[string]DapAdapterConfig, len(DefaultDapAdapters))
	for name, config := range DefaultDapAdapters {
		adapters[name] = config
	}
	for _, file := range dapConfigFiles(cwd) {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		overrides := readOverrides(file)
		for name, config := range overrides {
			merged := mergeAdapterConfig(adapters[name], config)
			if merged.Command != "" {
				adapters[name] = merged
			}
		}
	}
	return adapters
}

// ResolveDapAdapter 查找命令可执行文件并补齐默认值。
func ResolveDapAdapter(name, cwd string) *ResolvedDapAdapter {
	configs := GetDapAdapterConfigs(cwd)
	config, ok := configs[name]
	if !ok {
		return nil
	}
	resolved := FindExecutable(config.Command)
	if resolved == nil {
		return nil
	}
	args := config.Args
	if args == nil {
		args = []string{}
	}
	connectMode := config.ConnectMode
	if connectMode == "" {
		connectMode = DapConnectModeStdio
	}
	languages := config.Languages
	if languages == nil {
		languages = []string{}
	}
	fileTypes := config.FileTypes
	if fileTypes == nil {
		fileTypes = []string{}
	}
	launchDefaults := config.LaunchDefaults
	if launchDefaults == nil {
		launchDefaults = map[string]any{}
	}
	attachDefaults := config.AttachDefaults
	if attachDefaults == nil {
		attachDefaults = map[string]any{}
	}
	return &ResolvedDapAdapter{
		Name:            name,
		Command:         config.Command,
		Args:            args,
		ConnectMode:     connectMode,
		Languages:       languages,
		FileTypes:       fileTypes,
		LaunchDefaults:  launchDefaults,
		AttachDefaults:  attachDefaults,
		Unverified:      config.Unverified,
		ResolvedCommand: *resolved,
	}
}

func orderedAdapterNames(configs map[string]DapAdapterConfig) []string {
	seen := map[string]bool{}
	names := make([]string, 0, len(configs))
	for _, name := range defaultAdapterOrder {
		if _, ok := configs[name]; ok && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	extras := make([]string, 0)
	for name := range configs {
		if !seen[name] {
			extras = append(extras, name)
		}
	}
	sort.Strings(extras)
	return append(names, extras...)
}

// GetAvailableAdapterNames 返回命令确实存在的适配器名。
func GetAvailableAdapterNames(cwd string) []string {
	configs := GetDapAdapterConfigs(cwd)
	names := make([]string, 0)
	for _, name := range orderedAdapterNames(configs) {
		if ResolveDapAdapter(name, cwd) != nil {
			names = append(names, name)
		}
	}
	return names
}

// AdapterSelection 是选择结果：已解析、不可用或没有匹配。
type AdapterSelection struct {
	Kind    string // "adapter" | "unavailable" | "none"
	Adapter *ResolvedDapAdapter
	Name    string
	Command string
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// SelectLaunchAdapter 按显式名称或程序扩展名选择启动适配器。
func SelectLaunchAdapter(program, cwd, explicit string) AdapterSelection {
	configs := GetDapAdapterConfigs(cwd)
	if explicit != "" {
		config, ok := configs[explicit]
		if !ok {
			return AdapterSelection{Kind: "none"}
		}
		adapter := ResolveDapAdapter(explicit, cwd)
		if adapter != nil {
			return AdapterSelection{Kind: "adapter", Adapter: adapter}
		}
		return AdapterSelection{Kind: "unavailable", Name: explicit, Command: config.Command}
	}
	extension := strings.ToLower(filepath.Ext(program))
	var candidates []string
	if extension != "" {
		for _, name := range orderedAdapterNames(configs) {
			if containsString(configs[name].FileTypes, extension) {
				candidates = append(candidates, name)
			}
		}
	} else {
		for _, name := range orderedAdapterNames(configs) {
			if name == "dlv" {
				candidates = append(candidates, name)
			}
		}
	}
	for _, name := range candidates {
		if adapter := ResolveDapAdapter(name, cwd); adapter != nil {
			return AdapterSelection{Kind: "adapter", Adapter: adapter}
		}
	}
	if len(candidates) > 0 {
		missing := candidates[0]
		return AdapterSelection{Kind: "unavailable", Name: missing, Command: configs[missing].Command}
	}
	return AdapterSelection{Kind: "none"}
}

// SelectAttachAdapter 选择可用于 attach 的适配器。
func SelectAttachAdapter(cwd, explicit string) AdapterSelection {
	configs := GetDapAdapterConfigs(cwd)
	var names []string
	if explicit != "" {
		names = []string{explicit}
	} else {
		names = orderedAdapterNames(configs)
	}
	for _, name := range names {
		config, ok := configs[name]
		if !ok {
			continue
		}
		if adapter := ResolveDapAdapter(name, cwd); adapter != nil {
			return AdapterSelection{Kind: "adapter", Adapter: adapter}
		}
		if explicit != "" {
			return AdapterSelection{Kind: "unavailable", Name: name, Command: config.Command}
		}
	}
	return AdapterSelection{Kind: "none"}
}
