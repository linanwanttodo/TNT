// 外部 agent 内核注册表：解析/校验内核配置、探测可执行文件、解析锁定的内核 id。
// 诚实原则：installed 只表示启动命令在 PATH 上找到，不表示 agent 已登录或可用。
// 来源：core/meeting/node/kernels.ts
package node

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// KernelConfig 是一条内核注册表配置。
type KernelConfig struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Source  string            `json:"source,omitempty"`
}

// KernelInfo 是展示给 GUI/CLI 的内核信息（不含 env，可能含密钥）。
type KernelInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	Installed bool     `json:"installed"`
	Source    string   `json:"source,omitempty"`
}

var kernelIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func jsString(value any) string {
	if value == nil {
		return "undefined"
	}
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return fmt.Sprint(value)
}

func kernelConfigToMap(k KernelConfig) map[string]any {
	m := map[string]any{
		"id":      k.ID,
		"name":    k.Name,
		"command": k.Command,
	}
	if k.Args != nil {
		args := make([]any, len(k.Args))
		for i, a := range k.Args {
			args[i] = a
		}
		m["args"] = args
	}
	if k.Env != nil {
		env := make(map[string]any, len(k.Env))
		for key, v := range k.Env {
			env[key] = v
		}
		m["env"] = env
	}
	return m
}

// ValidateKernel 校验一条注册表条目；格式错误时返回原因。
func ValidateKernel(raw any) (KernelConfig, error) {
	var kernel map[string]any
	switch v := raw.(type) {
	case nil:
		return KernelConfig{}, errors.New("Kernel definition is missing.")
	case map[string]any:
		kernel = v
	case KernelConfig:
		kernel = kernelConfigToMap(v)
	case *KernelConfig:
		if v == nil {
			return KernelConfig{}, errors.New("Kernel definition is missing.")
		}
		kernel = kernelConfigToMap(*v)
	default:
		return KernelConfig{}, errors.New("Kernel definition is missing.")
	}
	rawID := kernel["id"]
	id, idOK := rawID.(string)
	if !idOK || !kernelIDPattern.MatchString(id) {
		return KernelConfig{}, fmt.Errorf("Invalid kernel id %q: use letters, digits, \".\", \"_\" or \"-\".", jsString(rawID))
	}
	rawName := kernel["name"]
	name, nameOK := rawName.(string)
	if !nameOK || strings.TrimSpace(name) == "" {
		return KernelConfig{}, fmt.Errorf("Kernel %q needs a non-empty name.", id)
	}
	rawCommand := kernel["command"]
	command, commandOK := rawCommand.(string)
	if !commandOK || strings.TrimSpace(command) == "" {
		return KernelConfig{}, fmt.Errorf("Kernel %q needs a non-empty command.", id)
	}
	var args []string
	if rawArgs, present := kernel["args"]; present {
		items, isArray := rawArgs.([]any)
		if !isArray {
			if stringArgs, ok := rawArgs.([]string); ok {
				items = make([]any, len(stringArgs))
				for i, a := range stringArgs {
					items[i] = a
				}
				isArray = true
			}
		}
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
			return KernelConfig{}, fmt.Errorf("Kernel %q args must be an array of strings.", id)
		}
		for _, item := range items {
			args = append(args, item.(string))
		}
	}
	var env map[string]string
	if rawEnv, present := kernel["env"]; present {
		switch e := rawEnv.(type) {
		case map[string]any:
			env = make(map[string]string, len(e))
			for key, value := range e {
				s, ok := value.(string)
				if !ok {
					return KernelConfig{}, fmt.Errorf("Kernel %q env must be an object of string values.", id)
				}
				env[key] = s
			}
		case map[string]string:
			env = make(map[string]string, len(e))
			for key, value := range e {
				env[key] = value
			}
		default:
			return KernelConfig{}, fmt.Errorf("Kernel %q env must be an object of string values.", id)
		}
	}
	result := KernelConfig{
		ID:      id,
		Name:    strings.TrimSpace(name),
		Command: strings.TrimSpace(command),
	}
	if len(args) > 0 {
		result.Args = args
	}
	if len(env) > 0 {
		result.Env = env
	}
	return result, nil
}

// ParseKernelRegistry 解析设置里的内核注册表。格式错误条目记入 errors 并跳过，
// 重复 id 以后出现的为准（项目设置覆盖用户设置）。
func ParseKernelRegistry(raw any) ([]KernelConfig, []string) {
	if raw == nil {
		return []KernelConfig{}, []string{}
	}
	var entries []any
	switch v := raw.(type) {
	case []any:
		entries = v
	case []KernelConfig:
		entries = make([]any, len(v))
		for i, item := range v {
			entries[i] = item
		}
	case []map[string]any:
		entries = make([]any, len(v))
		for i, item := range v {
			entries[i] = item
		}
	default:
		return []KernelConfig{}, []string{"Kernel registry must be an array."}
	}
	byID := map[string]int{}
	kernels := []KernelConfig{}
	errorsList := []string{}
	for _, entry := range entries {
		kernel, err := ValidateKernel(entry)
		if err != nil {
			errorsList = append(errorsList, err.Error())
			continue
		}
		if index, exists := byID[kernel.ID]; exists {
			kernels[index] = kernel
		} else {
			byID[kernel.ID] = len(kernels)
			kernels = append(kernels, kernel)
		}
	}
	return kernels, errorsList
}

func envFromProcess() map[string]string {
	env := map[string]string{}
	for _, pair := range os.Environ() {
		if idx := strings.IndexByte(pair, '='); idx >= 0 {
			env[pair[:idx]] = pair[idx+1:]
		}
	}
	return env
}

// ProbeCommandOnPath 报告 command 是否能在进程 PATH（或按路径）解析为可执行文件。
func ProbeCommandOnPath(command string) bool {
	return ProbeCommandOnPathEnv(command, envFromProcess(), runtime.GOOS)
}

// ProbeCommandOnPathEnv 是带自定义 env 与平台的可测试版本。
func ProbeCommandOnPathEnv(command string, env map[string]string, platform string) bool {
	if command == "" {
		return false
	}
	var extensions []string
	if platform == "win32" {
		pathext := env["PATHEXT"]
		if pathext == "" {
			pathext = ".EXE;.CMD;.BAT;.COM"
		}
		for _, ext := range strings.Split(pathext, ";") {
			if ext != "" {
				extensions = append(extensions, ext)
			}
		}
	} else {
		extensions = []string{""}
	}
	isExecutable := func(candidate string) bool {
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		return info.Mode().Perm()&0o111 != 0
	}
	if strings.ContainsAny(command, "/\\") {
		for _, ext := range extensions {
			if isExecutable(command + ext) {
				return true
			}
		}
		return false
	}
	pathValue := env["PATH"]
	if pathValue == "" {
		pathValue = env["Path"]
	}
	delimiter := string(os.PathListSeparator)
	if platform == "win32" {
		delimiter = ";"
	}
	for _, dir := range strings.Split(pathValue, delimiter) {
		if dir == "" {
			continue
		}
		for _, ext := range extensions {
			if isExecutable(filepath.Join(dir, command+ext)) {
				return true
			}
		}
	}
	return false
}

// ListKernels 返回 GUI/CLI 可见内核列表（不含 env）。
func ListKernels(kernels []KernelConfig, probe func(command string) bool) []KernelInfo {
	if probe == nil {
		probe = ProbeCommandOnPath
	}
	out := make([]KernelInfo, 0, len(kernels))
	for _, kernel := range kernels {
		args := kernel.Args
		if args == nil {
			args = []string{}
		}
		out = append(out, KernelInfo{
			ID:        kernel.ID,
			Name:      kernel.Name,
			Command:   kernel.Command,
			Args:      args,
			Installed: probe(kernel.Command),
			Source:    kernel.Source,
		})
	}
	return out
}

// ResolveKernel 解析被锁定的内核 id，不存在时报错并列出可用内核。
func ResolveKernel(kernels []KernelConfig, kernelID string) (KernelConfig, error) {
	for _, candidate := range kernels {
		if candidate.ID == kernelID {
			return candidate, nil
		}
	}
	ids := make([]string, 0, len(kernels))
	for _, candidate := range kernels {
		ids = append(ids, candidate.ID)
	}
	available := strings.Join(ids, ", ")
	if available == "" {
		available = "(none)"
	}
	return KernelConfig{}, fmt.Errorf("Unknown agent kernel %q. Configured kernels: %s. Add it to the kernel registry setting before starting the meeting.", kernelID, available)
}
