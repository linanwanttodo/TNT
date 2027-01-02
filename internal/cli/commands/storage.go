// `tnt storage`：按分类展示状态目录（~/.tnt）的磁盘用量，
// `--clean <categories>` 在确认后删除所选分类。
//
// 来源：extensions/cli/src/commands/storage.ts
package commands

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/storage"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// StorageOptions 是 storage 命令的入参。
type StorageOptions struct {
	Clean   string
	Yes     bool
	JSON    bool
	Root    string
	Env     map[string]string
	Now     int64
	Write   func(text string)
	Confirm func(question string) (string, error)
	IsTTY   *bool
}

// StorageOutcome 是 storage 命令的结果。
type StorageOutcome struct {
	Report            storage.StorageUsageReport             `json:"report"`
	Cleaned           bool                                   `json:"cleaned"`
	NeedsConfirmation bool                                   `json:"needsConfirmation"`
	DeleteResult      *storage.DeleteStorageCategoriesResult `json:"deleteResult,omitempty"`
}

var cleanSelectionSplitPattern = regexp.MustCompile(`[,\s]+`)
var yesAnswerPattern = regexp.MustCompile(`^(?i)y(es)?$`)

func padStart(text string, width int) string {
	if len([]rune(text)) >= width {
		return text
	}
	return strings.Repeat(" ", width-len([]rune(text))) + text
}

func padEnd(text string, width int) string {
	if len([]rune(text)) >= width {
		return text
	}
	return text + strings.Repeat(" ", width-len([]rune(text)))
}

// FormatStorageReport 把用量报表渲染为供终端阅读的多行文本。
func FormatStorageReport(report storage.StorageUsageReport) string {
	lines := []string{
		i18n.T("storageCli.header", map[string]any{"root": report.Root}),
		i18n.T("storageCli.total", map[string]any{"size": storage.FormatStorageBytes(report.TotalBytes)}),
		"",
	}
	width := 8
	for _, category := range report.Categories {
		if length := len([]rune(category.Label)); length > width {
			width = length
		}
	}
	for _, category := range report.Categories {
		if category.SizeBytes == 0 && category.FileCount == 0 {
			continue
		}
		size := padStart(storage.FormatStorageBytes(category.SizeBytes), 10)
		files := i18n.T("storageCli.files", map[string]any{"count": category.FileCount})
		capText := ""
		if category.MaxBytes != nil {
			capText = i18n.T("storageCli.cap", map[string]any{"size": storage.FormatStorageBytes(*category.MaxBytes)})
			if category.SizeBytes > *category.MaxBytes {
				capText += i18n.T("storageCli.overCap", nil)
			}
		}
		lines = append(lines, "  "+padEnd(category.Label, width)+"  "+size+"  "+files+capText)
		description := "  " + strings.Repeat(" ", width) + "  " + category.Description
		if len(category.Paths) > 0 {
			description += "  [" + strings.Join(category.Paths, ", ") + "]"
		}
		lines = append(lines, description)
	}
	lines = append(lines, "", i18n.T("storageCli.configFiles", nil))
	for _, file := range report.ConfigFiles {
		lines = append(lines, "  "+file)
	}
	lines = append(lines, "")
	lines = append(lines, i18n.T("storageCli.caps", map[string]any{
		"index":       storage.FormatStorageBytes(report.Limits.IndexMaxBytes),
		"indexSource": string(report.LimitSources.Index),
		"cache":       storage.FormatStorageBytes(report.Limits.CacheMaxBytes),
		"cacheSource": string(report.LimitSources.Cache),
	}))
	lines = append(lines, i18n.T("storageCli.capHint", nil))
	if len(report.Warnings) > 0 {
		lines = append(lines, "", i18n.T("storageCli.warnings", nil))
		for _, warning := range report.Warnings {
			lines = append(lines, "  - "+warning)
		}
	}
	lines = append(lines, "")
	lines = append(lines, i18n.T("storageCli.deleteHint", nil))
	return strings.Join(lines, "\n")
}

func parseCleanSelection(raw string) ([]storage.StorageCategoryID, string) {
	tokens := []string{}
	for _, token := range cleanSelectionSplitPattern.Split(raw, -1) {
		token = strings.ToLower(strings.TrimSpace(token))
		if token != "" {
			tokens = append(tokens, token)
		}
	}
	if len(tokens) == 0 {
		return nil, i18n.T("storageCli.noCategories", nil)
	}
	for _, token := range tokens {
		if token == "all" {
			categories := make([]storage.StorageCategoryID, 0, len(storage.StorageCategories))
			for _, category := range storage.StorageCategories {
				if category.Deletable {
					categories = append(categories, category.ID)
				}
			}
			return categories, ""
		}
	}
	categoryIDs := make([]string, 0, len(storage.StorageCategoryIDs))
	for _, id := range storage.StorageCategoryIDs {
		categoryIDs = append(categoryIDs, string(id))
	}
	categories := []storage.StorageCategoryID{}
	for _, token := range tokens {
		known := false
		for _, id := range storage.StorageCategoryIDs {
			if string(id) == token {
				known = true
				break
			}
		}
		if !known {
			return nil, i18n.T("storageCli.unknownCategory", map[string]any{"category": token, "expected": strings.Join(categoryIDs, ", ")})
		}
		var definition *storage.StorageCategoryDef
		for i := range storage.StorageCategories {
			if string(storage.StorageCategories[i].ID) == token {
				definition = &storage.StorageCategories[i]
				break
			}
		}
		if definition == nil || !definition.Deletable {
			return nil, i18n.T("storageCli.cannotDelete", map[string]any{"category": token})
		}
		duplicate := false
		for _, existing := range categories {
			if existing == definition.ID {
				duplicate = true
				break
			}
		}
		if !duplicate {
			categories = append(categories, definition.ID)
		}
	}
	return categories, ""
}

func promptLine(question string) (string, error) {
	reader := bufio.NewReader(os.Stdin)
	fmt.Fprint(os.Stderr, question)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func stdinIsTTY() bool {
	if startup.IsAgent() {
		return false
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// StorageCommand 执行 storage 命令并返回结果。
func StorageCommand(options StorageOptions) (StorageOutcome, error) {
	root := options.Root
	if root == "" {
		root = coreutil.GetTntGlobalPath()
	}
	write := options.Write
	if write == nil {
		write = func(text string) { fmt.Println(text) }
	}
	report := storage.CollectStorageUsage(root, storage.CollectStorageUsageOptions{
		Env: options.Env,
		Now: options.Now,
	})
	outcome := StorageOutcome{Report: report}

	if options.Clean == "" {
		if options.JSON {
			encoded, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return outcome, err
			}
			write(string(encoded))
		} else {
			write(FormatStorageReport(report))
		}
		return outcome, nil
	}

	selection, selectionError := parseCleanSelection(options.Clean)
	if selectionError != "" {
		write(selectionError)
		return outcome, nil
	}
	selected := make([]storage.StorageCategoryUsage, 0, len(selection))
	selectedIDs := map[storage.StorageCategoryID]bool{}
	for _, id := range selection {
		selectedIDs[id] = true
	}
	var selectedBytes int64
	for _, category := range report.Categories {
		if selectedIDs[category.ID] {
			selected = append(selected, category)
			selectedBytes += category.SizeBytes
		}
	}
	selectionParts := make([]string, 0, len(selected))
	for _, category := range selected {
		selectionParts = append(selectionParts, fmt.Sprintf("%s (%s, %d files)", category.ID, storage.FormatStorageBytes(category.SizeBytes), category.FileCount))
	}
	selectionText := strings.Join(selectionParts, ", ")

	if !options.Yes {
		interactive := false
		if !options.JSON {
			if options.IsTTY != nil {
				interactive = *options.IsTTY
			} else {
				interactive = stdinIsTTY()
			}
		}
		if !interactive {
			outcome.NeedsConfirmation = true
			write(FormatStorageReport(report))
			write(i18n.T("storageCli.refuseDelete", map[string]any{"selection": selectionText}))
			return outcome, nil
		}
		write(FormatStorageReport(report))
		ask := options.Confirm
		if ask == nil {
			ask = promptLine
		}
		answer, err := ask(i18n.T("storageCli.confirmDelete", map[string]any{"selection": selectionText, "size": storage.FormatStorageBytes(selectedBytes)}))
		if err != nil {
			return outcome, err
		}
		if !yesAnswerPattern.MatchString(strings.TrimSpace(answer)) {
			outcome.NeedsConfirmation = true
			write(i18n.T("storageCli.aborted", nil))
			return outcome, nil
		}
	}

	result := storage.DeleteStorageCategories(root, selection)
	outcome.Cleaned = true
	outcome.DeleteResult = &result
	after := storage.CollectStorageUsage(root, storage.CollectStorageUsageOptions{
		Env: options.Env,
		Now: options.Now,
	})
	if options.JSON {
		payload := struct {
			Deleted storage.DeleteStorageCategoriesResult `json:"deleted"`
			Usage   storage.StorageUsageReport            `json:"usage"`
		}{Deleted: result, Usage: after}
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return outcome, err
		}
		write(string(encoded))
		return outcome, nil
	}
	idParts := make([]string, 0, len(selection))
	for _, id := range selection {
		idParts = append(idParts, string(id))
	}
	write(i18n.T("storageCli.deleted", map[string]any{"categories": strings.Join(idParts, ", "), "freed": storage.FormatStorageBytes(result.FreedBytes), "total": storage.FormatStorageBytes(after.TotalBytes)}))
	for _, deleteError := range result.Errors {
		write(i18n.T("storageCli.errorLine", map[string]any{"path": deleteError.Path, "message": deleteError.Message}))
	}
	return outcome, nil
}

// ScheduleAutoStorageCaps 在启动路径之外异步执行每日一次的容量上限检查。
// 失败只记录日志，绝不阻塞会话。TNT_STORAGE_CAPS=off 可关闭。
func ScheduleAutoStorageCaps() {
	go func() {
		result := storage.MaybeEnforceStorageCaps(coreutil.GetTntGlobalPath(), storage.EnforceStorageCapsOptions{}, 0)
		if !result.Ran || result.Report == nil {
			return
		}
		report := result.Report
		if len(report.Actions) > 0 {
			message := i18n.T("storageCli.capsApplied", map[string]any{"count": len(report.Actions), "size": storage.FormatStorageBytes(report.FreedBytes)})
			if report.Degraded {
				message += i18n.T("storageCli.capsIndexDropped", nil)
			}
			message += i18n.T("storageCli.capsKeepMore", nil)
			coreutil.SessionLog.Info(message)
		}
		for _, warning := range report.Warnings {
			coreutil.SessionLog.Warn(i18n.T("storageCli.capsWarning", map[string]any{"warning": warning}))
		}
	}()
}

// MigrateStorageLayout 把旧版散落的状态路径一次性迁移到规范布局。
func MigrateStorageLayout() {
	// 尽力而为：迁移失败时读取方仍可退回旧路径。
	storage.MigrateLegacyStorage(coreutil.GetTntGlobalPath())
}
