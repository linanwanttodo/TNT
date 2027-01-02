// 按分类删除状态目录内容：与用量报表共用同一分类器，符号链接只删链接本身。
// 来源：core/storage/delete.ts
package storage

import (
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"os"
	"path/filepath"
)

// StorageDeletedPath 是被删的一个条目。
type StorageDeletedPath struct {
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
	SizeBytes    int64  `json:"sizeBytes"`
}

// StorageDeleteError 是删除失败条目。
type StorageDeleteError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// StorageDeleteResult 是单分类删除结果。
type StorageDeleteResult struct {
	Category     StorageCategoryID    `json:"category"`
	DeletedPaths []StorageDeletedPath `json:"deletedPaths"`
	FreedBytes   int64                `json:"freedBytes"`
	Errors       []StorageDeleteError `json:"errors"`
}

// DeleteStorageCategoriesResult 是多分类删除结果。
type DeleteStorageCategoriesResult struct {
	Root       string                `json:"root"`
	Results    []StorageDeleteResult `json:"results"`
	FreedBytes int64                 `json:"freedBytes"`
	Errors     []StorageDeleteError  `json:"errors"`
}

func categoryDeletable(category StorageCategoryID) bool {
	for _, definition := range StorageCategories {
		if definition.ID == category {
			return definition.Deletable
		}
	}
	return false
}

func categoryKnown(category StorageCategoryID) bool {
	for _, definition := range StorageCategories {
		if definition.ID == category {
			return true
		}
	}
	return false
}

func measurePath(target string) int64 {
	stat, err := os.Lstat(target)
	if err != nil {
		return 0
	}
	if stat.Mode()&os.ModeSymlink != 0 || stat.Mode().IsRegular() {
		return stat.Size()
	}
	if !stat.IsDir() {
		return 0
	}
	var total int64
	entries, err := os.ReadDir(target)
	if err != nil {
		return 0
	}
	for _, entry := range entries {
		total += measurePath(filepath.Join(target, entry.Name()))
	}
	return total
}

// DeleteStorageCategory 删除一个分类；符号链接按链接删除、从不跟随。
func DeleteStorageCategory(root string, category StorageCategoryID) StorageDeleteResult {
	result := StorageDeleteResult{Category: category, DeletedPaths: []StorageDeletedPath{}, Errors: []StorageDeleteError{}}
	if !categoryKnown(category) {
		result.Errors = append(result.Errors, StorageDeleteError{Path: root, Message: i18n.T("storageCli.unknownCategory", map[string]any{"category": string(category), "expected": ""})})
		return result
	}
	if !categoryDeletable(category) {
		result.Errors = append(result.Errors, StorageDeleteError{Path: root, Message: i18n.T("storageCli.cannotDelete", map[string]any{"category": string(category)})})
		return result
	}
	var visit func(dir, relativeDir string)
	visit = func(dir, relativeDir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			relative := entry.Name()
			if relativeDir != "" {
				relative = relativeDir + "/" + entry.Name()
			}
			stat, err := os.Lstat(full)
			if err != nil {
				continue
			}
			// `.utils` 混合了语音模型（models）与一次性工具（cache），进入其子项而不是删除混合根。
			if relative == ".utils" {
				visit(full, relative)
				continue
			}
			categoryOfEntry := ClassifyRelativePath(relative)
			if categoryOfEntry == category {
				sizeBytes := measurePath(full)
				if err := os.RemoveAll(full); err != nil {
					result.Errors = append(result.Errors, StorageDeleteError{Path: full, Message: err.Error()})
					continue
				}
				result.DeletedPaths = append(result.DeletedPaths, StorageDeletedPath{Path: full, RelativePath: relative, SizeBytes: sizeBytes})
				result.FreedBytes += sizeBytes
				continue
			}
			if categoryOfEntry == "" && stat.IsDir() && stat.Mode()&os.ModeSymlink == 0 {
				visit(full, relative)
			}
		}
	}
	visit(root, "")
	return result
}

// DeleteStorageCategories 逐个删除多个分类，一个被拒绝不影响其余。
func DeleteStorageCategories(root string, categories []StorageCategoryID) DeleteStorageCategoriesResult {
	results := make([]StorageDeleteResult, 0, len(categories))
	var freedBytes int64
	errorsList := []StorageDeleteError{}
	for _, category := range categories {
		result := DeleteStorageCategory(root, category)
		results = append(results, result)
		freedBytes += result.FreedBytes
		for _, item := range result.Errors {
			errorsList = append(errorsList, StorageDeleteError{Path: item.Path, Message: string(result.Category) + ": " + item.Message})
		}
	}
	return DeleteStorageCategoriesResult{Root: root, Results: results, FreedBytes: freedBytes, Errors: errorsList}
}

// DeleteAllDeletableCategoriesResult 是全部可删分类删除的结果。
type DeleteAllDeletableCategoriesResult struct {
	DeleteStorageCategoriesResult
	RemainingBytes int64 `json:"remainingBytes"`
}

// DeleteAllDeletableCategories 删除所有可删分类（"clean all"/purge UI 使用）。
func DeleteAllDeletableCategories(root string) DeleteAllDeletableCategoriesResult {
	deletable := []StorageCategoryID{}
	for _, definition := range StorageCategories {
		if definition.Deletable {
			deletable = append(deletable, definition.ID)
		}
	}
	result := DeleteStorageCategories(root, deletable)
	var remaining int64
	for _, file := range ListStorageFiles(root) {
		remaining += file.SizeBytes
	}
	return DeleteAllDeletableCategoriesResult{DeleteStorageCategoriesResult: result, RemainingBytes: remaining}
}
