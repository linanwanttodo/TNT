// 外部内核注册表的 CLI 侧：用户设置文件的 acp.kernels，按 id 被项目设置覆盖；
// 除非 acp.discoverExternal 为 false，否则把 Zed / JetBrains / Android Studio
// 配置的 ACP 代理追加到列表末尾。那些文件只读，TNT 从不写入。
//
// 来源：extensions/cli/src/meeting/kernels.ts
package meeting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// KernelsLoadOptions 是加载选项。
type KernelsLoadOptions struct {
	HomeDir string
}

type settingsKernels struct {
	kernels          []KernelConfig
	errors           []string
	discoverExternal *bool
}

// shortcut: core/acp/externalDiscovery 与 core/meeting/node/kernels（14.1）落盘前，
// 这里内联最小解析与发现实现；落盘后改为调用它们的 ParseKernelRegistry /
// DiscoverExternalAcpBackends / MergeDiscoveredKernels。
var kernelIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func validateKernel(entry map[string]any) (KernelConfig, string) {
	id, _ := entry["id"].(string)
	if id == "" || !kernelIDPattern.MatchString(id) {
		return KernelConfig{}, `Invalid kernel id "` + stringifyAny(entry["id"]) + `": use letters, digits, ".", "_" or "-".`
	}
	name, _ := entry["name"].(string)
	if strings.TrimSpace(name) == "" {
		return KernelConfig{}, `Kernel "` + id + `" needs a non-empty name.`
	}
	command, _ := entry["command"].(string)
	if strings.TrimSpace(command) == "" {
		return KernelConfig{}, `Kernel "` + id + `" needs a non-empty command.`
	}
	var args []string
	if rawArgs, present := entry["args"]; present && rawArgs != nil {
		list, ok := rawArgs.([]any)
		if !ok {
			return KernelConfig{}, `Kernel "` + id + `" args must be an array of strings.`
		}
		for _, arg := range list {
			text, ok := arg.(string)
			if !ok {
				return KernelConfig{}, `Kernel "` + id + `" args must be an array of strings.`
			}
			args = append(args, text)
		}
	}
	var env map[string]string
	if rawEnv, present := entry["env"]; present && rawEnv != nil {
		record, ok := rawEnv.(map[string]any)
		if !ok {
			return KernelConfig{}, `Kernel "` + id + `" env must be an object of string values.`
		}
		env = map[string]string{}
		for key, value := range record {
			text, ok := value.(string)
			if !ok {
				return KernelConfig{}, `Kernel "` + id + `" env must be an object of string values.`
			}
			env[key] = text
		}
	}
	kernel := KernelConfig{ID: id, Name: strings.TrimSpace(name), Command: strings.TrimSpace(command)}
	if len(args) > 0 {
		kernel.Args = args
	}
	if len(env) > 0 {
		kernel.Env = env
	}
	return kernel, ""
}

func stringifyAny(value any) string {
	if value == nil {
		return "undefined"
	}
	if text, ok := value.(string); ok {
		return text
	}
	data, _ := json.Marshal(value)
	return string(data)
}

func parseKernelRegistry(raw any) ([]KernelConfig, []string) {
	if raw == nil {
		return []KernelConfig{}, []string{}
	}
	list, ok := raw.([]any)
	if !ok {
		return []KernelConfig{}, []string{"Kernel registry must be an array."}
	}
	byID := map[string]KernelConfig{}
	var order []string
	var errors []string
	for _, entry := range list {
		record, ok := entry.(map[string]any)
		if !ok {
			errors = append(errors, "Kernel definition is missing.")
			continue
		}
		kernel, detail := validateKernel(record)
		if detail != "" {
			errors = append(errors, detail)
			continue
		}
		if _, exists := byID[kernel.ID]; !exists {
			order = append(order, kernel.ID)
		}
		byID[kernel.ID] = kernel
	}
	kernels := make([]KernelConfig, 0, len(order))
	for _, id := range order {
		kernels = append(kernels, byID[id])
	}
	return kernels, errors
}

func readKernelsFrom(file string) settingsKernels {
	data, err := os.ReadFile(file)
	if err != nil {
		return settingsKernels{kernels: []KernelConfig{}, errors: []string{}}
	}
	var parsed struct {
		Acp *struct {
			Kernels          any   `json:"kernels"`
			DiscoverExternal *bool `json:"discoverExternal"`
		} `json:"acp"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return settingsKernels{kernels: []KernelConfig{}, errors: []string{}}
	}
	if parsed.Acp == nil {
		return settingsKernels{kernels: []KernelConfig{}, errors: []string{}}
	}
	kernels, errors := parseKernelRegistry(parsed.Acp.Kernels)
	return settingsKernels{kernels: kernels, errors: errors, discoverExternal: parsed.Acp.DiscoverExternal}
}

type externalSource struct {
	id      string
	label   string
	relPath []string
}

var externalAcpSources = []externalSource{
	{"zed", "Zed", []string{".config", "zed", "settings.json"}},
	{"jetbrains-air", "JetBrains Air", []string{".config", "JetBrains", "Air", "acp.json"}},
	{"jetbrains-legacy", "JetBrains (legacy)", []string{".jetbrains", "acp.json"}},
	{"android-studio", "Android Studio", []string{".android", "studio", "agent", "acp.json"}},
}

type discoveredBackend struct {
	name        string
	command     string
	args        []string
	env         map[string]string
	source      string
	sourceLabel string
}

func stripJSONComments(input string) string {
	var out strings.Builder
	inString := false
	for index := 0; index < len(input); index++ {
		char := input[index]
		if inString {
			out.WriteByte(char)
			if char == '\\' && index+1 < len(input) {
				out.WriteByte(input[index+1])
				index++
			} else if char == '"' {
				inString = false
			}
			continue
		}
		if char == '"' {
			inString = true
			out.WriteByte(char)
			continue
		}
		if char == '/' && index+1 < len(input) && input[index+1] == '/' {
			for index < len(input) && input[index] != '\n' {
				out.WriteByte(' ')
				index++
			}
			if index < len(input) {
				out.WriteByte('\n')
			}
			continue
		}
		if char == '/' && index+1 < len(input) && input[index+1] == '*' {
			out.WriteString("  ")
			index += 2
			for index < len(input) {
				if input[index] == '*' && index+1 < len(input) && input[index+1] == '/' {
					out.WriteString("  ")
					index += 2
					break
				}
				if input[index] == '\n' {
					out.WriteByte('\n')
				} else {
					out.WriteByte(' ')
				}
				index++
			}
			index--
			continue
		}
		if char == ',' {
			cursor := index + 1
			for cursor < len(input) && (input[cursor] == ' ' || input[cursor] == '\t' || input[cursor] == '\n' || input[cursor] == '\r') {
				cursor++
			}
			if cursor < len(input) && (input[cursor] == '}' || input[cursor] == ']') {
				continue
			}
		}
		out.WriteByte(char)
	}
	return out.String()
}

func discoverExternalAcpBackends(home string) ([]discoveredBackend, []string) {
	var backends []discoveredBackend
	var warnings []string
	seen := map[string]bool{}
	for _, source := range externalAcpSources {
		pathParts := append([]string{home}, source.relPath...)
		sourcePath := filepath.Join(pathParts...)
		data, err := os.ReadFile(sourcePath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			warnings = append(warnings, sourcePath+": could not be read; skipped.")
			continue
		}
		var document any
		if err := json.Unmarshal([]byte(stripJSONComments(string(data))), &document); err != nil {
			warnings = append(warnings, sourcePath+": invalid JSON; skipped.")
			continue
		}
		record, ok := document.(map[string]any)
		if !ok {
			warnings = append(warnings, sourcePath+": settings root must be a JSON object.")
			continue
		}
		raw, ok := record["agent_servers"]
		if !ok {
			raw = record["agentServers"]
		}
		if raw == nil {
			continue
		}
		servers, ok := raw.(map[string]any)
		if !ok {
			warnings = append(warnings, sourcePath+": agent_servers must be an object.")
			continue
		}
		for rawName, rawEntry := range servers {
			name := strings.TrimSpace(rawName)
			if name == "" {
				continue
			}
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				warnings = append(warnings, sourcePath+`: entry "`+rawName+`" must be an object; skipped.`)
				continue
			}
			commandValue, present := entry["command"]
			if !present {
				continue
			}
			command, ok := commandValue.(string)
			if !ok || strings.TrimSpace(command) == "" {
				warnings = append(warnings, sourcePath+`: entry "`+rawName+`" needs a non-empty command; skipped.`)
				continue
			}
			var args []string
			argsValid := true
			if rawArgs, present := entry["args"]; present && rawArgs != nil {
				list, ok := rawArgs.([]any)
				if !ok {
					argsValid = false
				} else {
					for _, item := range list {
						text, ok := item.(string)
						if !ok {
							argsValid = false
							break
						}
						args = append(args, text)
					}
				}
			}
			if !argsValid {
				warnings = append(warnings, sourcePath+`: entry "`+rawName+`" args must be an array of strings; skipped.`)
				continue
			}
			var env map[string]string
			envValid := true
			if rawEnv, present := entry["env"]; present && rawEnv != nil {
				record, ok := rawEnv.(map[string]any)
				if !ok {
					envValid = false
				} else {
					env = map[string]string{}
					for key, value := range record {
						text, ok := value.(string)
						if !ok {
							envValid = false
							break
						}
						env[key] = text
					}
				}
			}
			if !envValid {
				warnings = append(warnings, sourcePath+`: entry "`+rawName+`" env must be an object of string values; skipped.`)
				continue
			}
			key := strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.TrimSpace(command)
			if seen[key] {
				continue
			}
			seen[key] = true
			backends = append(backends, discoveredBackend{
				name: name, command: strings.TrimSpace(command), args: args, env: env,
				source: source.id, sourceLabel: source.label,
			})
		}
	}
	return backends, warnings
}

var kernelIDSlug = regexp.MustCompile(`[^a-z0-9]+`)

func kernelIDFromName(name string) string {
	slug := kernelIDSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "external"
	}
	return slug
}

func mergeDiscoveredKernels(configured []KernelConfig, discovered []discoveredBackend) []KernelConfig {
	configuredKeys := map[string]bool{}
	takenIDs := map[string]bool{}
	for _, kernel := range configured {
		configuredKeys[strings.ToLower(strings.TrimSpace(kernel.Name))+"\x00"+strings.TrimSpace(kernel.Command)] = true
		takenIDs[kernel.ID] = true
	}
	result := append([]KernelConfig{}, configured...)
	for _, backend := range discovered {
		key := strings.ToLower(strings.TrimSpace(backend.name)) + "\x00" + strings.TrimSpace(backend.command)
		if configuredKeys[key] {
			continue
		}
		base := kernelIDFromName(backend.name)
		id := base
		suffix := 2
		for takenIDs[id] {
			id = base + "-" + itoa(suffix)
			suffix++
		}
		takenIDs[id] = true
		configuredKeys[key] = true
		kernel := KernelConfig{ID: id, Name: backend.name, Command: backend.command, Args: backend.args, Env: backend.env, Source: backend.sourceLabel}
		result = append(result, kernel)
	}
	return result
}

// LoadMeetingKernels 加载配置的内核并追加发现的外部后端。
func LoadMeetingKernels(cwd string, options *KernelsLoadOptions) ([]KernelConfig, []string) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	home := ""
	if options != nil {
		home = options.HomeDir
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	user := readKernelsFrom(filepath.Join(util.GlobalDir(home), "settings.json"))
	project := readKernelsFrom(filepath.Join(cwd, ".tnt", "settings.json"))
	byID := map[string]KernelConfig{}
	var order []string
	for _, kernel := range append(append([]KernelConfig{}, user.kernels...), project.kernels...) {
		if _, exists := byID[kernel.ID]; !exists {
			order = append(order, kernel.ID)
		}
		byID[kernel.ID] = kernel
	}
	configured := make([]KernelConfig, 0, len(order))
	for _, id := range order {
		configured = append(configured, byID[id])
	}
	errors := append(append([]string{}, user.errors...), project.errors...)
	discoverExternal := true
	if user.discoverExternal != nil {
		discoverExternal = *user.discoverExternal
	}
	if project.discoverExternal != nil {
		discoverExternal = *project.discoverExternal
	}
	if !discoverExternal {
		return configured, errors
	}
	discovered, warnings := discoverExternalAcpBackends(home)
	return mergeDiscoveredKernels(configured, discovered), append(errors, warnings...)
}
