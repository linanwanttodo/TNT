// 状态目录的用量统计：不跟随符号链接遍历一次，把文件按分类归并成报表。
// 来源：core/storage/usage.ts
package storage

import (
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// StorageFileEntry 是遍历到的一个文件。
type StorageFileEntry struct {
	Path         string            `json:"path"`
	RelativePath string            `json:"relativePath"`
	SizeBytes    int64             `json:"sizeBytes"`
	MtimeMs      int64             `json:"mtimeMs"`
	Category     StorageCategoryID `json:"category"`
	IsSymlink    bool              `json:"isSymlink"`
}

// StorageCategoryUsage 是一个分类的用量。
type StorageCategoryUsage struct {
	ID          StorageCategoryID `json:"id"`
	Label       string            `json:"label"`
	Description string            `json:"description"`
	Deletable   bool              `json:"deletable"`
	Paths       []string          `json:"paths"`
	SizeBytes   int64             `json:"sizeBytes"`
	FileCount   int               `json:"fileCount"`
	MaxBytes    *int64            `json:"maxBytes,omitempty"`
}

// StorageUsageReport 是用量报表。
type StorageUsageReport struct {
	Root         string                 `json:"root"`
	GeneratedAt  string                 `json:"generatedAt"`
	TotalBytes   int64                  `json:"totalBytes"`
	Categories   []StorageCategoryUsage `json:"categories"`
	ConfigFiles  []string               `json:"configFiles"`
	Limits       StorageLimits          `json:"limits"`
	LimitSources struct {
		Index StorageLimitSource `json:"index"`
		Cache StorageLimitSource `json:"cache"`
	} `json:"limitSources"`
	Warnings []string `json:"warnings"`
}

// FormatStorageBytes 把字节数格式化为 KiB/MiB 等可读文本。
func FormatStorageBytes(bytes int64) string {
	if bytes < 0 {
		return "0 B"
	}
	if bytes < 1024 {
		return strconv.FormatInt(bytes, 10) + " B"
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	value := float64(bytes)
	unit := "B"
	for _, next := range units {
		value /= 1024
		unit = next
		if value < 1024 {
			break
		}
	}
	var rendered string
	if value >= 100 || value == math.Trunc(value) {
		rendered = strconv.FormatFloat(value, 'f', 0, 64)
	} else {
		rendered = strconv.FormatFloat(value, 'f', 1, 64)
	}
	return rendered + " " + unit
}

// ListStorageFiles 遍历状态目录（不跟随符号链接），返回带分类的文件清单。
func ListStorageFiles(root string) []StorageFileEntry {
	files := []StorageFileEntry{}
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
			category := ClassifyRelativePath(relative)
			if category == "" {
				category = CategoryOther
			}
			if stat.Mode()&os.ModeSymlink != 0 {
				files = append(files, StorageFileEntry{Path: full, RelativePath: relative, SizeBytes: stat.Size(), MtimeMs: stat.ModTime().UnixMilli(), Category: category, IsSymlink: true})
				continue
			}
			if stat.IsDir() {
				visit(full, relative)
				continue
			}
			if !stat.Mode().IsRegular() {
				continue
			}
			files = append(files, StorageFileEntry{Path: full, RelativePath: relative, SizeBytes: stat.Size(), MtimeMs: stat.ModTime().UnixMilli(), Category: category})
		}
	}
	visit(root, "")
	return files
}

// BuildStorageWarnings 在索引或缓存超限时生成告警文本。
func BuildStorageWarnings(usage []StorageCategoryUsage, limits StorageLimits) []string {
	warnings := []string{}
	for _, category := range usage {
		if category.ID == CategoryIndex && category.SizeBytes > limits.IndexMaxBytes {
			warnings = append(warnings, i18n.T("storage.warnIndex", map[string]any{"size": FormatStorageBytes(category.SizeBytes), "cap": FormatStorageBytes(limits.IndexMaxBytes)}))
		}
		if category.ID == CategoryCache && category.SizeBytes > limits.CacheMaxBytes {
			warnings = append(warnings, i18n.T("storage.warnCache", map[string]any{"size": FormatStorageBytes(category.SizeBytes), "cap": FormatStorageBytes(limits.CacheMaxBytes)}))
		}
	}
	return warnings
}

// CollectStorageUsageOptions 是用量采集参数。
type CollectStorageUsageOptions struct {
	Env    map[string]string
	Now    int64
	Limits *StorageLimits
}

// CollectStorageUsageSync 同步采集用量报表。
func CollectStorageUsageSync(root string, options CollectStorageUsageOptions) StorageUsageReport {
	resolved := ResolveStorageLimits(root, options.Env)
	limits := resolved.Limits
	if options.Limits != nil {
		limits = *options.Limits
	}
	files := ListStorageFiles(root)
	type bucket struct {
		sizeBytes int64
		fileCount int
		paths     map[string]struct{}
	}
	buckets := map[StorageCategoryID]*bucket{}
	for _, category := range StorageCategories {
		buckets[category.ID] = &bucket{paths: map[string]struct{}{}}
	}
	var totalBytes int64
	for _, file := range files {
		current, ok := buckets[file.Category]
		if !ok {
			continue
		}
		current.sizeBytes += file.SizeBytes
		current.fileCount++
		parts := strings.Split(file.RelativePath, "/")
		top := parts[0]
		if top == ".utils" {
			second := ""
			if len(parts) > 1 {
				second = parts[1]
			}
			top = ".utils/" + second
		}
		current.paths[top] = struct{}{}
		totalBytes += file.SizeBytes
	}
	categories := make([]StorageCategoryUsage, 0, len(StorageCategories))
	for _, definition := range StorageCategories {
		current := buckets[definition.ID]
		paths := make([]string, 0, len(current.paths))
		for pathName := range current.paths {
			paths = append(paths, pathName)
		}
		sort.Strings(paths)
		item := StorageCategoryUsage{
			ID:          definition.ID,
			Label:       storageCategoryLabel(definition),
			Description: storageCategoryDescription(definition),
			Deletable:   definition.Deletable,
			Paths:       paths,
			SizeBytes:   current.sizeBytes,
			FileCount:   current.fileCount,
		}
		if definition.ID == CategoryIndex {
			value := limits.IndexMaxBytes
			item.MaxBytes = &value
		} else if definition.ID == CategoryCache {
			value := limits.CacheMaxBytes
			item.MaxBytes = &value
		}
		categories = append(categories, item)
	}
	now := options.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	report := StorageUsageReport{
		Root:        root,
		GeneratedAt: time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z"),
		TotalBytes:  totalBytes,
		Categories:  categories,
		ConfigFiles: StorageConfigFiles(root),
		Limits:      limits,
		Warnings:    BuildStorageWarnings(categories, limits),
	}
	report.LimitSources.Index = resolved.Sources.Index
	report.LimitSources.Cache = resolved.Sources.Cache
	return report
}

// CollectStorageUsage 与 CollectStorageUsageSync 等价（保留异步 API 形状）。
func CollectStorageUsage(root string, options CollectStorageUsageOptions) StorageUsageReport {
	return CollectStorageUsageSync(root, options)
}

// StorageUsageRow 是 CLI 表格的一行。
type StorageUsageRow struct {
	ID     StorageCategoryID `json:"id"`
	Label  string            `json:"label"`
	Size   string            `json:"size"`
	Files  int               `json:"files"`
	Limit  string            `json:"limit,omitempty"`
	Status string            `json:"status,omitempty"`
}

// StorageUsageRows 把报表转成表格行。
func StorageUsageRows(report StorageUsageReport) []StorageUsageRow {
	rows := make([]StorageUsageRow, 0, len(report.Categories))
	for _, category := range report.Categories {
		row := StorageUsageRow{
			ID:    category.ID,
			Label: category.Label,
			Size:  FormatStorageBytes(category.SizeBytes),
			Files: category.FileCount,
		}
		if category.MaxBytes != nil {
			row.Limit = FormatStorageBytes(*category.MaxBytes)
			if category.SizeBytes > *category.MaxBytes {
				row.Status = "over"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func storageCategoryLabel(definition StorageCategoryDef) string {
	if definition.LabelKey != "" {
		return i18n.T(definition.LabelKey, nil)
	}
	return definition.Label
}

func storageCategoryDescription(definition StorageCategoryDef) string {
	if definition.DescriptionKey != "" {
		return i18n.T(definition.DescriptionKey, nil)
	}
	return definition.Description
}
