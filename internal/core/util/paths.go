// 全局状态目录（`~/.tnt` 或 TNT_GLOBAL_DIR）下的配置、会话、索引、日志与 prompts 路径辅助。
//
// 来源：core/util/paths.ts
package util

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core"
)

const defaultConfigTsContents = "export function modifyConfig(config: Config): Config {\n  return config;\n}"

// shortcut: core/config/types.ts 尚未落盘（batch 03），先写占位声明文件；
// 等 internal/core/config 导出 Types 后改为引用它。
const defaultConfigTypesContents = "export {};\n"

// SetConfigFilePermissions 把配置文件权限收紧到 0600（非 Windows）。
func SetConfigFilePermissions(filePath string) {
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.Chmod(filePath, 0o600); err != nil {
		fmt.Println("Failed to set permissions on", filePath, err)
	}
}

// pathsGlobalDir 解析全局目录：TNT_GLOBAL_DIR（相对路径按 cwd 转绝对）优先，否则 ~/.tnt。
func pathsGlobalDir() string {
	if override := os.Getenv("TNT_GLOBAL_DIR"); override != "" {
		if filepath.IsAbs(override) {
			return override
		}
		if resolved, err := filepath.Abs(override); err == nil {
			return resolved
		}
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".tnt")
}

// GetChromiumPath 返回下载的 Chromium 快照目录。
func GetChromiumPath() string {
	return filepath.Join(GetTntUtilsPath(), ".chromium-browser-snapshots")
}

// GetTntUtilsPath 返回下载工具与 repo map 所在的 cache/utils 目录（不存在时创建）。
func GetTntUtilsPath() string {
	utilsPath := filepath.Join(GetTntGlobalPath(), "cache", "utils")
	_ = os.MkdirAll(utilsPath, 0o755)
	return utilsPath
}

// GetGlobalTntIgnorePath 返回全局 .tntignore 路径（不存在时创建空文件）。
func GetGlobalTntIgnorePath() string {
	ignorePath := filepath.Join(GetTntGlobalPath(), ".tntignore")
	if !fileExists(ignorePath) {
		_ = os.WriteFile(ignorePath, []byte(""), 0o644)
	}
	return ignorePath
}

// GetTntGlobalPath 返回全局状态目录（~/.tnt 或 TNT_GLOBAL_DIR）。
func GetTntGlobalPath() string {
	globalPath := pathsGlobalDir()
	if !fileExists(globalPath) {
		_ = os.MkdirAll(globalPath, 0o755)
	}
	return globalPath
}

// GetSessionsFolderPath 返回 sessions 目录。
func GetSessionsFolderPath() string {
	sessionsPath := filepath.Join(GetTntGlobalPath(), "sessions")
	if !fileExists(sessionsPath) {
		_ = os.MkdirAll(sessionsPath, 0o755)
	}
	return sessionsPath
}

// GetIndexFolderPath 返回索引目录。
func GetIndexFolderPath() string {
	indexPath := filepath.Join(GetTntGlobalPath(), "index")
	if !fileExists(indexPath) {
		_ = os.MkdirAll(indexPath, 0o755)
	}
	return indexPath
}

// GetGlobalContextFilePath 返回 globalContext.json 路径。
func GetGlobalContextFilePath() string {
	return filepath.Join(GetIndexFolderPath(), "globalContext.json")
}

var sessionIDValidationPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// GetSessionFilePath 返回会话文件路径；会话 id 只允许字母数字下划线和连字符，防止路径穿越。
func GetSessionFilePath(sessionID string) (string, error) {
	if !sessionIDValidationPattern.MatchString(sessionID) {
		return "", fmt.Errorf("Invalid session id: %s", sessionID)
	}
	return filepath.Join(GetSessionsFolderPath(), sessionID+".json"), nil
}

// GetSessionsListPath 返回 sessions.json 路径（不存在时写入空数组）。
func GetSessionsListPath() string {
	filePath := filepath.Join(GetSessionsFolderPath(), "sessions.json")
	if !fileExists(filePath) {
		_ = os.WriteFile(filePath, []byte("[]"), 0o644)
	}
	return filePath
}

// GetConfigJsonPath 返回 config.json 路径。
func GetConfigJsonPath() string {
	return filepath.Join(GetTntGlobalPath(), "config.json")
}

// GetConfigYamlPath 返回 config.yaml 路径；首次运行时写入默认配置。
func GetConfigYamlPath(ideType ...core.IdeType) string {
	configPath := filepath.Join(GetTntGlobalPath(), "config.yaml")
	exists := fileExists(configPath)
	isEmpty := false
	if exists {
		if data, err := os.ReadFile(configPath); err == nil {
			isEmpty = strings.TrimSpace(string(data)) == ""
		}
	}
	needsCreation := !exists && !fileExists(GetConfigJsonPath())

	if needsCreation || isEmpty {
		defaultConfig := map[string]any{
			"name":   "Main Config",
			"models": []any{},
		}
		if encoded, err := yaml.Marshal(defaultConfig); err == nil {
			_ = os.WriteFile(configPath, encoded, 0o644)
			SetConfigFilePermissions(configPath)
		}
	}
	return configPath
}

// GetPrimaryConfigFilePath 优先返回 config.yaml，其次 config.json。
func GetPrimaryConfigFilePath() string {
	configYamlPath := GetConfigYamlPath()
	if fileExists(configYamlPath) {
		return configYamlPath
	}
	return GetConfigJsonPath()
}

// GetConfigTsPath 返回 config.ts 路径，并补齐 types/core/index.d.ts 与 package.json。
func GetConfigTsPath() string {
	configPath := filepath.Join(GetTntGlobalPath(), "config.ts")
	if !fileExists(configPath) {
		_ = os.WriteFile(configPath, []byte(defaultConfigTsContents), 0o644)
	}

	typesPath := filepath.Join(GetTntGlobalPath(), "types")
	_ = os.MkdirAll(typesPath, 0o755)
	corePath := filepath.Join(typesPath, "core")
	_ = os.MkdirAll(corePath, 0o755)
	packageJSONPath := filepath.Join(GetTntGlobalPath(), "package.json")
	if !fileExists(packageJSONPath) {
		packageJSON, _ := json.Marshal(map[string]any{
			"name":        "tnt-config",
			"version":     "1.0.0",
			"description": "My TNT Configuration",
			"main":        "config.js",
		})
		_ = os.WriteFile(packageJSONPath, packageJSON, 0o644)
	}

	_ = os.WriteFile(filepath.Join(corePath, "index.d.ts"), []byte(defaultConfigTypesContents), 0o644)
	return configPath
}

// GetConfigJsPath 返回编译后的 config.js 路径（不会自动创建）。
func GetConfigJsPath() string {
	return filepath.Join(GetTntGlobalPath(), "out", "config.js")
}

// GetTsConfigPath 返回 tsconfig.json 路径（不存在时写入默认内容）。
func GetTsConfigPath() string {
	tsConfigPath := filepath.Join(GetTntGlobalPath(), "tsconfig.json")
	if !fileExists(tsConfigPath) {
		contents, _ := json.MarshalIndent(map[string]any{
			"compilerOptions": map[string]any{
				"target":                           "ESNext",
				"useDefineForClassFields":          true,
				"lib":                              []string{"DOM", "DOM.Iterable", "ESNext"},
				"allowJs":                          true,
				"skipLibCheck":                     true,
				"esModuleInterop":                  false,
				"allowSyntheticDefaultImports":     true,
				"strict":                           true,
				"forceConsistentCasingInFileNames": true,
				"module":                           "System",
				"moduleResolution":                 "Node",
				"noEmit":                           false,
				"noEmitOnError":                    false,
				"outFile":                          "./out/config.js",
				"typeRoots":                        []string{"./node_modules/@types", "./types"},
			},
			"include": []string{"./config.ts"},
		}, "", "  ")
		_ = os.WriteFile(tsConfigPath, contents, 0o644)
	}
	return tsConfigPath
}

// GetTntRcPath 返回 .tntrc.json 路径（不存在时写入 disableIndexing: true）。
func GetTntRcPath() string {
	tntrcPath := filepath.Join(GetTntGlobalPath(), ".tntrc.json")
	if !fileExists(tntrcPath) {
		contents, _ := json.MarshalIndent(map[string]any{"disableIndexing": true}, "", "  ")
		_ = os.WriteFile(tntrcPath, contents, 0o644)
	}
	return tntrcPath
}

func getDevDataPath() string {
	devDataPath := filepath.Join(GetTntGlobalPath(), "dev_data")
	if !fileExists(devDataPath) {
		_ = os.MkdirAll(devDataPath, 0o755)
	}
	return devDataPath
}

// GetDevDataSqlitePath 返回 devdata.sqlite 路径。
func GetDevDataSqlitePath() string {
	return filepath.Join(getDevDataPath(), "devdata.sqlite")
}

// GetDevDataFilePath 返回某个事件在指定 schema 下的 jsonl 路径。
func GetDevDataFilePath(eventName string, schema string) string {
	versionPath := filepath.Join(getDevDataPath(), schema)
	if !fileExists(versionPath) {
		_ = os.MkdirAll(versionPath, 0o755)
	}
	return filepath.Join(versionPath, eventName+".jsonl")
}

func editConfigJson(callback func(core.SerializedTntConfig) core.SerializedTntConfig) {
	data, err := os.ReadFile(GetConfigJsonPath())
	if err != nil {
		fmt.Println("Error reading config.json:", err)
		return
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		fmt.Println("config.json is not a valid object")
		return
	}
	if _, ok := parsed.(map[string]any); !ok {
		fmt.Println("config.json is not a valid object")
		return
	}
	var config core.SerializedTntConfig
	if err := json.Unmarshal(data, &config); err != nil {
		fmt.Println("config.json is not a valid object")
		return
	}
	updated := callback(config)
	encoded, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		fmt.Println("Error merging JSON", err)
		return
	}
	_ = WriteFileAtomically(GetConfigJsonPath(), string(encoded))
}

func editConfigYaml(callback func(map[string]any) map[string]any) {
	configPath := GetConfigYamlPath()
	data, err := os.ReadFile(configPath)
	if err != nil {
		fmt.Println("Error reading config.yaml:", err)
		return
	}
	var config map[string]any
	if err := yaml.Unmarshal(data, &config); err != nil || config == nil {
		fmt.Println("config.yaml is not a valid object")
		return
	}
	updated := callback(config)
	encoded, err := yaml.Marshal(updated)
	if err != nil {
		fmt.Println("Error merging YAML", err)
		return
	}
	_ = WriteFileAtomically(configPath, string(encoded))
	SetConfigFilePermissions(configPath)
}

// EditConfigFile 编辑主配置文件：优先 config.yaml，其次 config.json。
func EditConfigFile(
	configJsonCallback func(core.SerializedTntConfig) core.SerializedTntConfig,
	configYamlCallback func(map[string]any) map[string]any,
) {
	if fileExists(GetConfigYamlPath()) {
		editConfigYaml(configYamlCallback)
	} else if fileExists(GetConfigJsonPath()) {
		editConfigJson(configJsonCallback)
	}
}

func getMigrationsFolderPath() string {
	migrationsPath := filepath.Join(GetTntGlobalPath(), ".migrations")
	if !fileExists(migrationsPath) {
		_ = os.MkdirAll(migrationsPath, 0o755)
	}
	return migrationsPath
}

// Migrate 执行一次性迁移并写入标记文件；id 不能逃出 .migrations 目录。
func Migrate(id string, callback func() error, onAlreadyComplete func()) error {
	if os.Getenv("NODE_ENV") == "test" {
		return callback()
	}

	migrationsPath := getMigrationsFolderPath()
	migrationsRoot, err := filepath.Abs(migrationsPath)
	if err != nil {
		return err
	}
	migrationPath, err := filepath.Abs(filepath.Join(migrationsRoot, id))
	if err != nil {
		return err
	}
	if migrationPath != migrationsRoot && !strings.HasPrefix(migrationPath, migrationsRoot+string(filepath.Separator)) {
		return fmt.Errorf("Migration id escapes the migrations root: %s", id)
	}

	if !fileExists(migrationPath) {
		fmt.Println("Running migration:", id)
		_ = os.WriteFile(migrationPath, []byte(""), 0o644)
		if err := callback(); err != nil {
			fmt.Println("Migration", id, "failed", err)
		}
	} else if onAlreadyComplete != nil {
		onAlreadyComplete()
	}
	return nil
}

// GetIndexSqlitePath 返回索引 sqlite 路径。
func GetIndexSqlitePath() string {
	return filepath.Join(GetIndexFolderPath(), "index.sqlite")
}

// GetLanceDbPath 返回 LanceDB 目录。
func GetLanceDbPath() string {
	return filepath.Join(GetIndexFolderPath(), "lancedb")
}

// GetTabAutocompleteCacheSqlitePath 返回补全缓存 sqlite 路径。
func GetTabAutocompleteCacheSqlitePath() string {
	return filepath.Join(GetIndexFolderPath(), "autocompleteCache.sqlite")
}

// GetDocsSqlitePath 返回 docs 索引 sqlite 路径。
func GetDocsSqlitePath() string {
	return filepath.Join(GetIndexFolderPath(), "docs.sqlite")
}

// GetTntDotEnv 读取全局 .env 文件内容为 map；文件不存在时返回空 map。
func GetTntDotEnv() map[string]string {
	result := map[string]string{}
	filePath := filepath.Join(GetTntGlobalPath(), ".env")
	data, err := os.ReadFile(filePath)
	if err != nil {
		return result
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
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
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		} else if idx := strings.Index(value, " #"); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
		result[key] = value
	}
	return result
}

// GetLogsDirPath 返回 logs 目录。
func GetLogsDirPath() string {
	logsPath := filepath.Join(GetTntGlobalPath(), "logs")
	if !fileExists(logsPath) {
		_ = os.MkdirAll(logsPath, 0o755)
	}
	return logsPath
}

// GetCoreLogsPath 返回 core.log 路径。
func GetCoreLogsPath() string {
	return filepath.Join(GetLogsDirPath(), "core.log")
}

// GetPromptLogsPath 返回 prompt.log 路径。
func GetPromptLogsPath() string {
	return filepath.Join(GetLogsDirPath(), "prompt.log")
}

// GetGlobalFolderWithName 返回全局目录下的指定子目录路径。
func GetGlobalFolderWithName(name string) string {
	return filepath.Join(GetTntGlobalPath(), name)
}

// GetGlobalPromptsPath 返回 prompts 目录路径。
func GetGlobalPromptsPath() string {
	return GetGlobalFolderWithName("prompts")
}

// PromptFile 是一个 .prompt 文件路径与内容。
type PromptFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ReadAllGlobalPromptFiles 递归读取目录下所有 .prompt 文件。
func ReadAllGlobalPromptFiles(folderPaths ...string) []PromptFile {
	folderPath := GetGlobalPromptsPath()
	if len(folderPaths) > 0 {
		folderPath = folderPaths[0]
	}
	if !fileExists(folderPath) {
		return nil
	}
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		return nil
	}
	var promptFiles []PromptFile
	for _, entry := range entries {
		filePath := filepath.Join(folderPath, entry.Name())
		info, err := os.Stat(filePath)
		if err != nil {
			continue
		}
		if info.IsDir() {
			promptFiles = append(promptFiles, ReadAllGlobalPromptFiles(filePath)...)
		} else if strings.HasSuffix(entry.Name(), ".prompt") {
			if data, err := os.ReadFile(filePath); err == nil {
				promptFiles = append(promptFiles, PromptFile{Path: filePath, Content: string(data)})
			}
		}
	}
	return promptFiles
}

// GetRepoMapFilePath 返回 repo_map.txt 路径。
func GetRepoMapFilePath() string {
	return filepath.Join(GetTntUtilsPath(), "repo_map.txt")
}

// GetEsbuildBinaryPath 返回 esbuild 二进制路径。
func GetEsbuildBinaryPath() string {
	return filepath.Join(GetTntUtilsPath(), "esbuild")
}

// MigrateV1DevDataFiles 把旧版 dev_data 文件名迁移到 v1 schema 目录。
func MigrateV1DevDataFiles() {
	devDataPath := getDevDataPath()
	moveIfExists := func(oldFileName, newFileName string) {
		oldFilePath := filepath.Join(devDataPath, oldFileName+".jsonl")
		if !fileExists(oldFilePath) {
			return
		}
		newFilePath := GetDevDataFilePath(newFileName, "0.1.0")
		if fileExists(newFilePath) {
			return
		}
		if data, err := os.ReadFile(oldFilePath); err == nil {
			if err := os.WriteFile(newFilePath, data, 0o644); err == nil {
				_ = os.Remove(oldFilePath)
			}
		}
	}
	moveIfExists("tokens_generated", "tokensGenerated")
	moveIfExists("chat", "chatFeedback")
	moveIfExists("quickEdit", "quickEdit")
	moveIfExists("autocomplete", "autocomplete")
}

// GetLocalEnvironmentDotFilePath 返回 .local 环境文件路径。
func GetLocalEnvironmentDotFilePath() string {
	return filepath.Join(GetTntGlobalPath(), ".local")
}

// GetStagingEnvironmentDotFilePath 返回 .staging 环境文件路径。
func GetStagingEnvironmentDotFilePath() string {
	return filepath.Join(GetTntGlobalPath(), ".staging")
}

// GetDiffsDirectoryPath 返回 .diffs 目录。
func GetDiffsDirectoryPath() string {
	diffsPath := filepath.Join(GetTntGlobalPath(), ".diffs")
	_ = os.MkdirAll(diffsPath, 0o755)
	return diffsPath
}

// IsFileWithinFolder 判断文件 URI/路径是否位于指定文件夹内（同一路径也算）。
func IsFileWithinFolder(fileURI, folderPath string) bool {
	if fileURI == "" || folderPath == "" {
		return false
	}
	parsePath := func(raw string) (string, string, error) {
		if strings.Contains(raw, "://") {
			parsed, err := url.Parse(raw)
			if err != nil {
				return "", "", err
			}
			return parsed.Scheme, parsed.Path, nil
		}
		return "file", raw, nil
	}
	fileScheme, filePath, err := parsePath(fileURI)
	if err != nil {
		fmt.Println("Error in isFileWithinFolder:", err)
		return false
	}
	if fileScheme == "" {
		fileScheme = "file"
	}
	if decoded, err := url.PathUnescape(filePath); err == nil {
		filePath = decoded
	}
	folderWithScheme := folderPath
	if !strings.Contains(folderPath, "://") {
		slash := "/"
		if strings.HasPrefix(folderPath, "/") {
			slash = ""
		}
		folderWithScheme = fileScheme + "://" + slash + folderPath
	}
	_, folderClean, err := parsePath(folderWithScheme)
	if err != nil {
		fmt.Println("Error in isFileWithinFolder:", err)
		return false
	}
	if decoded, err := url.PathUnescape(folderClean); err == nil {
		folderClean = decoded
	}
	filePath = strings.TrimSuffix(filePath, "/")
	folderClean = strings.TrimSuffix(folderClean, "/")
	return filePath == folderClean || strings.HasPrefix(filePath, folderClean+"/")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
