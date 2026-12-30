// 配置层通用工具：模型增删、按角色查找模型、Linux LanceDB CPU 体检查询、
// 提示词模板序列化，以及少量 paths/uri 辅助函数（paths.ts 由 batch 02 搬运，
// 此处先提供本包所需的等价最小实现，待其落盘后可改为复用）。
//
// 来源：core/config/util.ts
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ConfigJsonPath 返回 <globalDir>/config.json。
func ConfigJsonPath() string {
	return filepath.Join(util.GlobalDir(""), "config.json")
}

// ConfigYamlPath 返回 <globalDir>/config.yaml；文件缺失（且无 config.json）或为空时写入默认配置。
func ConfigYamlPath() string {
	p := filepath.Join(util.GlobalDir(""), "config.yaml")
	_, err := os.Stat(p)
	exists := err == nil
	isEmpty := exists && func() bool {
		data, err := os.ReadFile(p)
		return err == nil && strings.TrimSpace(string(data)) == ""
	}()
	_, jsonErr := os.Stat(ConfigJsonPath())
	needsCreation := !exists && jsonErr != nil
	if needsCreation || isEmpty {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("name: Main Config\nmodels: []\n"), 0o644)
		SetConfigFilePermissions(p)
	}
	return p
}

// PrimaryConfigFilePath 返回 config.yaml（存在时）否则 config.json。
func PrimaryConfigFilePath() string {
	yamlPath := ConfigYamlPath()
	if _, err := os.Stat(yamlPath); err == nil {
		return yamlPath
	}
	return ConfigJsonPath()
}

// SetConfigFilePermissions 把配置文件权限收紧为 0600（Windows 跳过）。
func SetConfigFilePermissions(filePath string) {
	if runtime.GOOS == "win32" {
		return
	}
	if err := os.Chmod(filePath, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "Failed to set permissions on "+filePath+":", err)
	}
}

// TntDotEnv 读取 <globalDir>/.env；文件不存在返回空 map。
func TntDotEnv() map[string]string {
	filepathGlobal := filepath.Join(util.GlobalDir(""), ".env")
	raw, err := os.ReadFile(filepathGlobal)
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		value := strings.TrimSpace(line[eq+1:])
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		} else if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			value = value[1 : len(value)-1]
		}
		out[key] = value
	}
	return out
}

// editConfigFile 编辑 config.yaml 或 config.json（与 TS editConfigFile 行为一致）。
func editConfigFile(jsonCallback func(map[string]any) map[string]any, yamlCallback func(map[string]any) map[string]any) {
	yamlPath := ConfigYamlPath()
	if _, err := os.Stat(yamlPath); err == nil {
		raw, err := os.ReadFile(yamlPath)
		if err != nil {
			return
		}
		var parsed map[string]any
		if err := yaml.Unmarshal(raw, &parsed); err != nil || parsed == nil {
			fmt.Fprintln(os.Stderr, "config.yaml is not a valid object")
			return
		}
		parsed = yamlCallback(parsed)
		encoded, err := yaml.Marshal(parsed)
		if err != nil {
			return
		}
		_ = util.WriteFileAtomically(yamlPath, string(encoded))
		SetConfigFilePermissions(yamlPath)
		return
	}
	if _, err := os.Stat(ConfigJsonPath()); err == nil {
		raw, err := os.ReadFile(ConfigJsonPath())
		if err != nil {
			return
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
			fmt.Fprintln(os.Stderr, "config.json is not a valid object")
			return
		}
		parsed = jsonCallback(parsed)
		encoded, err := json.MarshalIndent(parsed, "", "  ")
		if err != nil {
			return
		}
		_ = util.WriteFileAtomically(ConfigJsonPath(), string(encoded))
	}
}

func modelsOf(config map[string]any) []any {
	list, _ := config["models"].([]any)
	return list
}

func stringifyModel(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// AddModel 把模型加入 config 文件；若同模型已存在则跳过；标题冲突时追加 " (N)" 后缀。
func AddModel(model core.JSONModelDescription, role string) {
	// 用 map 承载模型，保持与 JSON 序列化一致的可比较文本。
	var modelMap map[string]any
	raw, _ := json.Marshal(model)
	_ = json.Unmarshal(raw, &modelMap)

	editConfigFile(
		func(config map[string]any) map[string]any {
			models := modelsOf(config)
			target := stringifyModel(modelMap)
			for _, existing := range models {
				if stringifyModel(existing) == target {
					return config
				}
			}
			numMatches := 0
			for _, existing := range models {
				entry, _ := existing.(map[string]any)
				title, _ := entry["title"].(string)
				if strings.HasPrefix(title, model.Title) {
					numMatches++
				}
			}
			if numMatches > 0 {
				model.Title = fmt.Sprintf("%s (%d)", model.Title, numMatches)
				modelMap["title"] = model.Title
			}
			config["models"] = append(models, modelMap)
			if role != "" {
				experimental, _ := config["experimental"].(map[string]any)
				if experimental == nil {
					experimental = map[string]any{}
				}
				modelRoles, _ := experimental["modelRoles"].(map[string]any)
				if modelRoles == nil {
					modelRoles = map[string]any{}
				}
				modelRoles[role] = model.Title
				experimental["modelRoles"] = modelRoles
				config["experimental"] = experimental
			}
			return config
		},
		func(config map[string]any) map[string]any {
			models := modelsOf(config)
			numMatches := 0
			for _, existing := range models {
				entry, _ := existing.(map[string]any)
				name, _ := entry["name"].(string)
				if strings.HasPrefix(name, model.Title) {
					numMatches++
				}
			}
			if numMatches > 0 {
				model.Title = fmt.Sprintf("%s (%d)", model.Title, numMatches)
			}
			if _, ok := config["models"]; !ok {
				config["models"] = []any{}
			}
			var capabilities []string
			if model.Capabilities != nil {
				if model.Capabilities.Tools != nil && *model.Capabilities.Tools {
					capabilities = append(capabilities, "tool_use")
				}
				if model.Capabilities.UploadImage != nil && *model.Capabilities.UploadImage {
					capabilities = append(capabilities, "image_input")
				}
			}
			desc := map[string]any{
				"name":     model.Title,
				"provider": model.Provider,
				"model":    model.Model,
			}
			if model.APIKey != "" {
				desc["apiKey"] = model.APIKey
			}
			if model.APIBase != "" {
				desc["apiBase"] = model.APIBase
			}
			if model.ContextLength != 0 {
				desc["contextLength"] = model.ContextLength
			}
			if model.MaxStopWords != 0 {
				desc["maxStopWords"] = model.MaxStopWords
			}
			if model.CompletionOptions != nil {
				desc["defaultCompletionOptions"] = model.CompletionOptions
			}
			if len(capabilities) > 0 {
				desc["capabilities"] = capabilities
			}
			config["models"] = append(modelsOf(config), desc)
			return config
		},
	)
}

// DeleteModel 从配置文件中按标题删除模型。
func DeleteModel(title string) {
	editConfigFile(
		func(config map[string]any) map[string]any {
			var kept []any
			for _, existing := range modelsOf(config) {
				entry, _ := existing.(map[string]any)
				if t, _ := entry["title"].(string); t == title {
					continue
				}
				kept = append(kept, existing)
			}
			config["models"] = kept
			return config
		},
		func(config map[string]any) map[string]any {
			var kept []any
			for _, existing := range modelsOf(config) {
				entry, _ := existing.(map[string]any)
				if n, _ := entry["name"].(string); n == title {
					continue
				}
				kept = append(kept, existing)
			}
			config["models"] = kept
			return config
		},
	)
}

// llmStringField 用反射读取 ILLM 实现上的 Title/Model 等字段或同名方法。
// 这是过渡桥：核心 ILLM 接口只声明行为，不声明字段。
func llmStringField(llm core.ILLM, field string) string {
	if llm == nil {
		return ""
	}
	value := reflect.ValueOf(llm)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if f := value.FieldByName(field); f.IsValid() && f.Kind() == reflect.String {
			return f.String()
		}
	}
	if method := reflect.ValueOf(llm).MethodByName(field); method.IsValid() && method.Type().NumIn() == 0 && method.Type().NumOut() == 1 {
		result := method.Call(nil)
		if result[0].Kind() == reflect.String {
			return result[0].String()
		}
	}
	return ""
}

// GetModelByRole 按 experimental.modelRoles 的角色标题在 chat 模型桶里查找模型。
func GetModelByRole(config *core.TntConfig, role string) core.ILLM {
	if config == nil || config.Experimental == nil || config.Experimental.ModelRoles == nil {
		return nil
	}
	roleTitle := experimentalModelRole(config.Experimental.ModelRoles, role)
	if roleTitle == "" {
		return nil
	}
	for _, model := range config.ModelsByRole["chat"] {
		if llmStringField(model, "Title") == roleTitle {
			return model
		}
	}
	return nil
}

func experimentalModelRole(roles *core.ExperimentalModelRoles, role string) string {
	switch role {
	case "inlineEdit":
		return roles.InlineEdit
	case "applyCodeBlock":
		return roles.ApplyCodeBlock
	case "repoMapFileSelection":
		return roles.RepoMapFileSelection
	}
	return ""
}

// isSupportedLanceDbCpuTargetForLinux 判断当前 Linux x64 CPU 是否支持 LanceDB 二进制（AVX2+FMA）。
// 非 x64 一律支持；/proc/cpuinfo 不可读时默认支持。
func IsSupportedLanceDbCpuTargetForLinux(ide core.IDE) bool {
	ctx := &util.GlobalContext{}
	if value, ok := ctx.Get("isSupportedLanceDbCpuTargetForLinux"); ok {
		if cached, ok := value.(bool); ok {
			return cached
		}
	}

	if runtime.GOARCH != "amd64" {
		_ = ctx.Update("isSupportedLanceDbCpuTargetForLinux", true)
		return true
	}

	cpuInfo, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return true
	}
	flags := strings.ToLower(string(cpuInfo))
	supported := true
	if flags != "" {
		supported = strings.Contains(flags, "avx2") && strings.Contains(flags, "fma")
	}
	if !supported && ide != nil {
		go func() {
			_, _ = ide.ShowToast(
				context.Background(), "warning",
				"Codebase indexing disabled - Your Linux system lacks required CPU features (AVX2, FMA)",
			)
		}()
	}
	_ = ctx.Update("isSupportedLanceDbCpuTargetForLinux", supported)
	return supported
}

// SerializePromptTemplates 把可能是函数的模板转成可 JSON 序列化的字符串（函数变空串）。
func SerializePromptTemplates(templates map[string]core.PromptTemplate) map[string]string {
	if templates == nil {
		return nil
	}
	out := make(map[string]string, len(templates))
	for key, template := range templates {
		if str, ok := template.(string); ok {
			out[key] = str
		} else {
			out[key] = ""
		}
	}
	return out
}
