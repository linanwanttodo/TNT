// 状态目录（~/.tnt 或 TNT_GLOBAL_DIR）的磁盘布局：每个持久文件归属唯一分类，
// 供存储报表、限额与分类删除共用同一套分类规则。
// 来源：core/storage/layout.ts
package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// StorageCategoryID 是存储分类标识。
type StorageCategoryID string

const (
	CategorySessions StorageCategoryID = "sessions"
	CategoryIndex    StorageCategoryID = "index"
	CategoryCache    StorageCategoryID = "cache"
	CategoryLogs     StorageCategoryID = "logs"
	CategoryModels   StorageCategoryID = "models"
	CategoryPlugins  StorageCategoryID = "plugins"
	CategoryConfig   StorageCategoryID = "config"
	CategoryInstall  StorageCategoryID = "install"
	CategoryOther    StorageCategoryID = "other"
)

// StorageCategoryDef 是一个分类的展示与可删除性定义。
type StorageCategoryDef struct {
	ID             StorageCategoryID `json:"id"`
	Label          string            `json:"label"`
	LabelKey       string            `json:"labelKey,omitempty"`
	Description    string            `json:"description"`
	DescriptionKey string            `json:"descriptionKey,omitempty"`
	// Deletable 表示 `tnt storage --clean <id>` / GUI 可以删除它。
	Deletable bool `json:"deletable"`
}

// StorageCategories 是分类清单（与 TS 顺序一致）。
var StorageCategories = []StorageCategoryDef{
	{ID: CategorySessions, Label: "Sessions", LabelKey: "storageCat.sessions.label", Description: "Conversations, trash, sidecars and input history", DescriptionKey: "storageCat.sessions.desc", Deletable: true},
	{ID: CategoryIndex, Label: "Index", LabelKey: "storageCat.index.label", Description: "Code index, embeddings cache and repo maps", DescriptionKey: "storageCat.index.desc", Deletable: true},
	{ID: CategoryCache, Label: "Cache", LabelKey: "storageCat.cache.label", Description: "Disposable downloads and spilled tool output", DescriptionKey: "storageCat.cache.desc", Deletable: true},
	{ID: CategoryLogs, Label: "Logs", LabelKey: "storageCat.logs.label", Description: "Logs, dev data and the audit trail", DescriptionKey: "storageCat.logs.desc", Deletable: true},
	{ID: CategoryModels, Label: "Models", LabelKey: "storageCat.models.label", Description: "Downloaded local models (voice)", DescriptionKey: "storageCat.models.desc", Deletable: true},
	{ID: CategoryPlugins, Label: "Plugins", LabelKey: "storageCat.plugins.label", Description: "Plugins, skills, agents, rules and team memory", DescriptionKey: "storageCat.plugins.desc", Deletable: true},
	{ID: CategoryConfig, Label: "Config", LabelKey: "storageCat.config.label", Description: "Settings, models, credentials references and rules", DescriptionKey: "storageCat.config.desc", Deletable: true},
	{ID: CategoryInstall, Label: "Install", LabelKey: "storageCat.install.label", Description: "Installed CLI program (use `tnt uninstall` to remove)", DescriptionKey: "storageCat.install.desc", Deletable: false},
	{ID: CategoryOther, Label: "Other", LabelKey: "storageCat.other.label", Description: "Files not yet assigned to a category", DescriptionKey: "storageCat.other.desc", Deletable: false},
}

// StorageCategoryIDs 是分类 id 顺序列表。
var StorageCategoryIDs = func() []StorageCategoryID {
	ids := make([]StorageCategoryID, 0, len(StorageCategories))
	for _, category := range StorageCategories {
		ids = append(ids, category.ID)
	}
	return ids
}()

var entryCategories = map[string]StorageCategoryID{
	"sessions":            CategorySessions,
	"trash":               CategorySessions,
	"backups":             CategorySessions,
	"attachments":         CategorySessions,
	"tool-results":        CategorySessions,
	"cache-breaks":        CategorySessions,
	"block-overflow":      CategorySessions,
	"subagent-runs.json":  CategorySessions,
	"input_history.json":  CategorySessions,
	"input_history.jsonl": CategorySessions,

	"index":     CategoryIndex,
	"repo-map":  CategoryIndex,
	"code-mode": CategoryIndex,

	"cache":       CategoryCache,
	"tool-output": CategoryCache,

	"logs":     CategoryLogs,
	"dev_data": CategoryLogs,
	"audit":    CategoryLogs,

	"models": CategoryModels,

	"plugins":  CategoryPlugins,
	"skills":   CategoryPlugins,
	"agents":   CategoryPlugins,
	"commands": CategoryPlugins,
	"prompts":  CategoryPlugins,
	"rules":    CategoryPlugins,
	"teams":    CategoryPlugins,
	"memory":   CategoryPlugins,
	"themes":   CategoryPlugins,

	".tntrc.json":              CategoryConfig,
	".tntignore":               CategoryConfig,
	".migrations":              CategoryConfig,
	".onboarding_complete":     CategoryConfig,
	".retention-state.json":    CategoryConfig,
	".storage-caps-state.json": CategoryConfig,
	".env":                     CategoryConfig,
	".local":                   CategoryConfig,
	".staging":                 CategoryConfig,
	"TNT":                      CategoryConfig,
	"TNT.md":                   CategoryConfig,
	"automations":              CategoryConfig,
	"automations.json":         CategoryConfig,
	"config.ts":                CategoryConfig,
	"config.yaml":              CategoryConfig,
	"config.json":              CategoryConfig,
	"mcp.json":                 CategoryConfig,
	"mcpServers":               CategoryConfig,
	"out":                      CategoryConfig,
	"package.json":             CategoryConfig,
	"permissions.yaml":         CategoryConfig,
	"settings.json":            CategoryConfig,
	"trusted-projects.json":    CategoryConfig,
	"tsconfig.json":            CategoryConfig,
	"types":                    CategoryConfig,
	"webui-projects.json":      CategoryConfig,
	"webui-providers.json":     CategoryConfig,
	"webui-token":              CategoryConfig,
	"workflows":                CategoryConfig,
	"autonomous":               CategoryConfig,
	"scheduled":                CategoryConfig,
	"zcode-home":               CategoryConfig,

	"cli": CategoryInstall,
}

var entryPrefixCategories = []struct {
	prefix   string
	category StorageCategoryID
}{
	{"config.yaml.bak", CategoryConfig},
	{"config.json.bak", CategoryConfig},
}

// ClassifyRelativePath 按顶层条目名把相对路径归入分类；无法归类返回空串。
func ClassifyRelativePath(relativePath string) StorageCategoryID {
	normalized := strings.ReplaceAll(relativePath, string(filepath.Separator), "/")
	normalized = strings.TrimPrefix(normalized, "./")
	normalized = strings.TrimRight(normalized, "/")
	if normalized == "" {
		return ""
	}
	// `.utils` 本身是混合根目录（旧安装的语音模型在其下）；其子项逐个分类。
	if normalized == ".utils" {
		return ""
	}
	if strings.HasPrefix(normalized, ".utils/") {
		if normalized == ".utils/voice-models" || strings.HasPrefix(normalized, ".utils/voice-models/") {
			return CategoryModels
		}
		return CategoryCache
	}
	first := strings.Split(normalized, "/")[0]
	if direct, ok := entryCategories[first]; ok {
		return direct
	}
	for _, rule := range entryPrefixCategories {
		if strings.HasPrefix(first, rule.prefix) {
			return rule.category
		}
	}
	return CategoryOther
}

// LegacyMove 是一次旧路径到规范路径的迁移。
type LegacyMove struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// LegacyStorageMoves 是一次性整合迁移清单；顺序重要：`.utils` 最后移动，
// 其语音模型已先被移出。
var LegacyStorageMoves = []LegacyMove{
	{From: ".utils/voice-models", To: "models/voice"},
	{From: "repo-map", To: "index/repo-map"},
	{From: "tool-output", To: "cache/tool-output"},
	{From: ".utils", To: "cache/utils"},
}

// StorageMigrationSkipped 是跳过的一次迁移及原因。
type StorageMigrationSkipped struct {
	Move   LegacyMove `json:"move"`
	Reason string     `json:"reason"`
}

// StorageMigrationError 是失败的一次迁移。
type StorageMigrationError struct {
	Move    LegacyMove `json:"move"`
	Message string     `json:"message"`
}

// StorageMigrationResult 是迁移结果。
type StorageMigrationResult struct {
	Moved   []LegacyMove              `json:"moved"`
	Skipped []StorageMigrationSkipped `json:"skipped"`
	Errors  []StorageMigrationError   `json:"errors"`
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(current)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		info, err := entry.Info()
		mode := fs.FileMode(0o644)
		if err == nil {
			mode = info.Mode().Perm()
		}
		return os.WriteFile(target, data, mode)
	})
}

func movePath(source, destination string) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	if err := os.Rename(source, destination); err != nil {
		// 跨设备重命名失败时可复制后删除。
		if !errors.Is(err, os.ErrInvalid) && !strings.Contains(strings.ToLower(err.Error()), "cross-device") && !strings.Contains(strings.ToLower(err.Error()), "exdev") {
			return err
		}
		if copyErr := copyTree(source, destination); copyErr != nil {
			return copyErr
		}
		return os.RemoveAll(source)
	}
	return nil
}

func pathExists(target string) bool {
	_, err := os.Lstat(target)
	return err == nil
}

// MigrateLegacyStorage 把旧顶层数据移动进规范子目录；幂等、尽力而为。
func MigrateLegacyStorage(root string) StorageMigrationResult {
	result := StorageMigrationResult{Moved: []LegacyMove{}, Skipped: []StorageMigrationSkipped{}, Errors: []StorageMigrationError{}}
	for _, move := range LegacyStorageMoves {
		source := filepath.Join(root, filepath.FromSlash(move.From))
		destination := filepath.Join(root, filepath.FromSlash(move.To))
		if !pathExists(source) {
			continue
		}
		if pathExists(destination) {
			result.Skipped = append(result.Skipped, StorageMigrationSkipped{Move: move, Reason: "destination already exists"})
			continue
		}
		// 语音模型自己的迁移因目标已存在被跳过时，不要把语音模型吞进 cache。
		if move.From == ".utils" && pathExists(filepath.Join(root, ".utils", "voice-models")) {
			result.Skipped = append(result.Skipped, StorageMigrationSkipped{Move: move, Reason: "legacy voice models are still present"})
			continue
		}
		if err := movePath(source, destination); err != nil {
			result.Errors = append(result.Errors, StorageMigrationError{Move: move, Message: err.Error()})
			continue
		}
		result.Moved = append(result.Moved, move)
	}
	return result
}

// StorageConfigFiles 返回状态目录里的配置文件路径。
func StorageConfigFiles(root string) []string {
	return []string{filepath.Join(root, "settings.json"), filepath.Join(root, "config.yaml")}
}

// StorageUtilsDir 是下载工具的规范缓存目录（~/.tnt/cache/utils）。
func StorageUtilsDir(root string) string {
	return filepath.Join(root, "cache", "utils")
}

// StorageVoiceModelsDir 是语音模型目录；读取时优先规范位置，但迁移未跑时仍能找到旧目录。
func StorageVoiceModelsDir(root string, forRead bool) string {
	canonical := filepath.Join(root, "models", "voice")
	if forRead {
		legacy := filepath.Join(root, ".utils", "voice-models")
		if !pathExists(canonical) && pathExists(legacy) {
			return legacy
		}
	}
	return canonical
}

// StorageRepoMapDir 是仓库地图缓存目录。
func StorageRepoMapDir(root string, forRead bool) string {
	canonical := filepath.Join(root, "index", "repo-map")
	if forRead {
		legacy := filepath.Join(root, "repo-map")
		if !pathExists(canonical) && pathExists(legacy) {
			return legacy
		}
	}
	return canonical
}

// StorageToolOutputDir 是工具输出缓存目录。
func StorageToolOutputDir(root string) string {
	return filepath.Join(root, "cache", "tool-output")
}
