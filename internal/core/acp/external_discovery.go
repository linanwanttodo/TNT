// 发现其它本地工具配置的 ACP 后端（Zed、JetBrains Air、旧版 ~/.jetbrains、Android Studio）。
// 读取严格只读；缺失文件正常，不可读或格式错误写入 warnings 后跳过，其余来源照常加载。
// 来源：core/acp/externalDiscovery.ts
package acp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/meeting/node"
)

// ExternalAcpSourceID 是外部工具来源标识。
type ExternalAcpSourceID string

const (
	ExternalSourceZed             ExternalAcpSourceID = "zed"
	ExternalSourceJetBrainsAir    ExternalAcpSourceID = "jetbrains-air"
	ExternalSourceJetBrainsLegacy ExternalAcpSourceID = "jetbrains-legacy"
	ExternalSourceAndroidStudio   ExternalAcpSourceID = "android-studio"
)

// ExternalAcpSourceDefinition 描述一个外部工具配置位置。
type ExternalAcpSourceDefinition struct {
	ID            ExternalAcpSourceID
	Label         string
	RelativePaths [][]string
}

// ExternalACPSources 是全部已知来源及其候选设置文件（相对用户主目录）。
var ExternalACPSources = []ExternalAcpSourceDefinition{
	{
		ID:            ExternalSourceZed,
		Label:         "Zed",
		RelativePaths: [][]string{{".config", "zed", "settings.json"}},
	},
	{
		ID:            ExternalSourceJetBrainsAir,
		Label:         "JetBrains Air",
		RelativePaths: [][]string{{".config", "JetBrains", "Air", "acp.json"}},
	},
	{
		ID:            ExternalSourceJetBrainsLegacy,
		Label:         "JetBrains (legacy)",
		RelativePaths: [][]string{{".jetbrains", "acp.json"}},
	},
	{
		ID:            ExternalSourceAndroidStudio,
		Label:         "Android Studio",
		RelativePaths: [][]string{{".android", "studio", "agent", "acp.json"}},
	},
}

// DiscoveredExternalBackend 是一个发现到的外部 ACP 后端。
type DiscoveredExternalBackend struct {
	Name        string              `json:"name"`
	Command     string              `json:"command"`
	Args        []string            `json:"args,omitempty"`
	Env         map[string]string   `json:"env,omitempty"`
	Source      ExternalAcpSourceID `json:"source"`
	SourceLabel string              `json:"sourceLabel"`
	SourcePath  string              `json:"sourcePath"`
}

// ExternalDiscoveryOptions 是发现选项。
type ExternalDiscoveryOptions struct {
	HomeDir string
	Sources []ExternalAcpSourceID
}

// ExternalDiscoveryResult 是发现结果。
type ExternalDiscoveryResult struct {
	Backends []DiscoveredExternalBackend `json:"backends"`
	Warnings []string                    `json:"warnings"`
	Files    []string                    `json:"files"`
}

// StripJSONComments 去除 JSONC 中的行/块注释与尾随逗号，保留字符串内容；
// 注释替换为空格/换行以保持偏移稳定。结果可直接交给 encoding/json。
func StripJSONComments(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	runes := []rune(input)
	var inString bool
	for index := 0; index < len(runes); {
		char := runes[index]
		var next rune
		if index+1 < len(runes) {
			next = runes[index+1]
		}
		if inString {
			out.WriteRune(char)
			if char == '\\' && index+1 < len(runes) {
				out.WriteRune(next)
				index += 2
				continue
			}
			if char == '"' {
				inString = false
			}
			index++
			continue
		}
		if char == '"' {
			inString = true
			out.WriteRune(char)
			index++
			continue
		}
		if char == '/' && next == '/' {
			for index < len(runes) && runes[index] != '\n' {
				out.WriteByte(' ')
				index++
			}
			continue
		}
		if char == '/' && next == '*' {
			out.WriteString("  ")
			index += 2
			for index < len(runes) {
				if runes[index] == '*' && index+1 < len(runes) && runes[index+1] == '/' {
					out.WriteString("  ")
					index += 2
					break
				}
				if runes[index] == '\n' {
					out.WriteRune('\n')
				} else {
					out.WriteByte(' ')
				}
				index++
			}
			continue
		}
		out.WriteRune(char)
		index++
	}
	return stripTrailingCommas(out.String())
}

func stripTrailingCommas(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	runes := []rune(input)
	var inString bool
	for index := 0; index < len(runes); index++ {
		char := runes[index]
		if inString {
			out.WriteRune(char)
			if char == '\\' && index+1 < len(runes) {
				out.WriteRune(runes[index+1])
				index++
			} else if char == '"' {
				inString = false
			}
			continue
		}
		if char == '"' {
			inString = true
			out.WriteRune(char)
			continue
		}
		if char == ',' {
			cursor := index + 1
			for cursor < len(runes) && unicode.IsSpace(runes[cursor]) {
				cursor++
			}
			if cursor < len(runes) && (runes[cursor] == '}' || runes[cursor] == ']') {
				continue
			}
		}
		out.WriteRune(char)
	}
	return out.String()
}

// orderedObject 保留 JSON 对象的键顺序（Go map 无序，而发现结果顺序需与文件一致）。
type orderedObject struct {
	keys   []string
	values map[string]any
}

func decodeOrderedJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeOrderedValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected trailing data")
	}
	return value, nil
}

func decodeOrderedValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); ok {
		switch delim {
		case '{':
			obj := &orderedObject{values: map[string]any{}}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := keyTok.(string)
				value, err := decodeOrderedValue(dec)
				if err != nil {
					return nil, err
				}
				obj.keys = append(obj.keys, key)
				obj.values[key] = value
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return obj, nil
		case '[':
			arr := []any{}
			for dec.More() {
				value, err := decodeOrderedValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, value)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
	}
	return tok, nil
}

func parseAgentServers(document any, source ExternalAcpSourceDefinition, sourcePath string, warnings *[]string) []DiscoveredExternalBackend {
	root, ok := document.(*orderedObject)
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("%s: settings root must be a JSON object.", sourcePath))
		return nil
	}
	raw, present := root.values["agent_servers"]
	if !present || raw == nil {
		raw = root.values["agentServers"]
	}
	if raw == nil {
		return nil
	}
	servers, ok := raw.(*orderedObject)
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("%s: agent_servers must be an object.", sourcePath))
		return nil
	}
	backends := []DiscoveredExternalBackend{}
	for _, rawName := range servers.keys {
		rawEntry := servers.values[rawName]
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		entry, ok := rawEntry.(*orderedObject)
		if !ok {
			*warnings = append(*warnings, fmt.Sprintf("%s: entry \"%s\" must be an object; skipped.", sourcePath, rawName))
			continue
		}
		commandValue, hasCommand := entry.values["command"]
		if !hasCommand {
			continue
		}
		command, isString := commandValue.(string)
		if !isString || strings.TrimSpace(command) == "" {
			*warnings = append(*warnings, fmt.Sprintf("%s: entry \"%s\" needs a non-empty command; skipped.", sourcePath, rawName))
			continue
		}
		var args []string
		if argsValue, present := entry.values["args"]; present {
			items, isArray := argsValue.([]any)
			valid := isArray
			if valid {
				for _, item := range items {
					if _, ok := item.(string); !ok {
						valid = false
						break
					}
				}
			}
			if !valid {
				*warnings = append(*warnings, fmt.Sprintf("%s: entry \"%s\" args must be an array of strings; skipped.", sourcePath, rawName))
				continue
			}
			for _, item := range items {
				args = append(args, item.(string))
			}
		}
		var env map[string]string
		if envValue, present := entry.values["env"]; present {
			envObj, isObject := envValue.(*orderedObject)
			valid := isObject
			if valid {
				for _, key := range envObj.keys {
					if _, ok := envObj.values[key].(string); !ok {
						valid = false
						break
					}
				}
			}
			if !valid {
				*warnings = append(*warnings, fmt.Sprintf("%s: entry \"%s\" env must be an object of string values; skipped.", sourcePath, rawName))
				continue
			}
			if len(envObj.keys) > 0 {
				env = make(map[string]string, len(envObj.keys))
				for _, key := range envObj.keys {
					env[key] = envObj.values[key].(string)
				}
			}
		}
		backend := DiscoveredExternalBackend{
			Name:        name,
			Command:     strings.TrimSpace(command),
			Source:      source.ID,
			SourceLabel: source.Label,
			SourcePath:  sourcePath,
		}
		if len(args) > 0 {
			backend.Args = args
		}
		if len(env) > 0 {
			backend.Env = env
		}
		backends = append(backends, backend)
	}
	return backends
}

// DiscoverExternalAcpBackends 扫描已知来源并返回去重后的后端列表。
func DiscoverExternalAcpBackends(options ExternalDiscoveryOptions) ExternalDiscoveryResult {
	home := options.HomeDir
	if home == "" {
		if dir, err := os.UserHomeDir(); err == nil {
			home = dir
		}
	}
	var allowed map[ExternalAcpSourceID]bool
	if len(options.Sources) > 0 {
		allowed = make(map[ExternalAcpSourceID]bool, len(options.Sources))
		for _, id := range options.Sources {
			allowed[id] = true
		}
	}
	backends := []DiscoveredExternalBackend{}
	warnings := []string{}
	files := []string{}

	for _, source := range ExternalACPSources {
		if allowed != nil && !allowed[source.ID] {
			continue
		}
		for _, relative := range source.RelativePaths {
			parts := append([]string{home}, relative...)
			sourcePath := filepath.Join(parts...)
			data, err := os.ReadFile(sourcePath)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				warnings = append(warnings, fmt.Sprintf("%s: could not be read; skipped.", sourcePath))
				continue
			}
			document, err := decodeOrderedJSON([]byte(StripJSONComments(string(data))))
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: invalid JSON; skipped.", sourcePath))
				continue
			}
			files = append(files, sourcePath)
			backends = append(backends, parseAgentServers(document, source, sourcePath, &warnings)...)
		}
	}

	return ExternalDiscoveryResult{
		Backends: DedupeDiscoveredBackends(backends),
		Warnings: warnings,
		Files:    files,
	}
}

// DedupeDiscoveredBackends 按显示名加命令去重，保留最先出现的来源。
func DedupeDiscoveredBackends(backends []DiscoveredExternalBackend) []DiscoveredExternalBackend {
	seen := map[string]bool{}
	unique := make([]DiscoveredExternalBackend, 0, len(backends))
	for _, backend := range backends {
		key := kernelDedupeKey(backend.Name, backend.Command)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, backend)
	}
	return unique
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)
var trimDashes = regexp.MustCompile(`^-+|-+$`)

// KernelIDFromName 把显示名转成稳定 slug；空结果回退 "external"。
func KernelIDFromName(name string) string {
	slug := strings.ToLower(strings.TrimSpace(name))
	slug = nonSlugChars.ReplaceAllString(slug, "-")
	slug = trimDashes.ReplaceAllString(slug, "")
	if slug == "" {
		return "external"
	}
	return slug
}

func kernelDedupeKey(name, command string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.TrimSpace(command)
}

// MergeDiscoveredOptions 是合并发现内核的选项。
type MergeDiscoveredOptions struct {
	Configured  []node.KernelConfig
	Discovered  []DiscoveredExternalBackend
	ReservedIDs []string
}

// MergeDiscoveredKernels 把发现到的后端追加到已配置内核之后。
// 名称+命令与已配置项相同的发现项被丢弃，发现项内部也去重；id 冲突时追加数字后缀。
func MergeDiscoveredKernels(options MergeDiscoveredOptions) []node.KernelConfig {
	configuredKeys := make(map[string]bool, len(options.Configured))
	takenIDs := make(map[string]bool, len(options.ReservedIDs)+len(options.Configured))
	for _, id := range options.ReservedIDs {
		takenIDs[id] = true
	}
	for _, kernel := range options.Configured {
		configuredKeys[kernelDedupeKey(kernel.Name, kernel.Command)] = true
		takenIDs[kernel.ID] = true
	}
	added := []node.KernelConfig{}
	for _, backend := range DedupeDiscoveredBackends(options.Discovered) {
		key := kernelDedupeKey(backend.Name, backend.Command)
		if configuredKeys[key] {
			continue
		}
		base := KernelIDFromName(backend.Name)
		id := base
		suffix := 2
		for takenIDs[id] {
			id = fmt.Sprintf("%s-%d", base, suffix)
			suffix++
		}
		takenIDs[id] = true
		configuredKeys[key] = true
		kernel := node.KernelConfig{
			ID:      id,
			Name:    backend.Name,
			Command: backend.Command,
			Source:  backend.SourceLabel,
		}
		if len(backend.Args) > 0 {
			kernel.Args = append([]string(nil), backend.Args...)
		}
		if len(backend.Env) > 0 {
			kernel.Env = make(map[string]string, len(backend.Env))
			for k, v := range backend.Env {
				kernel.Env[k] = v
			}
		}
		added = append(added, kernel)
	}
	kernels := make([]node.KernelConfig, 0, len(options.Configured)+len(added))
	kernels = append(kernels, options.Configured...)
	kernels = append(kernels, added...)
	return kernels
}
