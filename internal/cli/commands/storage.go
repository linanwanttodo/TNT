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
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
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
		"TNT storage: " + report.Root,
		"Total: " + storage.FormatStorageBytes(report.TotalBytes),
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
		files := "(" + strconv.Itoa(category.FileCount) + " files)"
		capText := ""
		if category.MaxBytes != nil {
			capText = "  cap " + storage.FormatStorageBytes(*category.MaxBytes)
			if category.SizeBytes > *category.MaxBytes {
				capText += "  OVER CAP"
			}
		}
		lines = append(lines, "  "+padEnd(category.Label, width)+"  "+size+"  "+files+capText)
		description := "  " + strings.Repeat(" ", width) + "  " + category.Description
		if len(category.Paths) > 0 {
			description += "  [" + strings.Join(category.Paths, ", ") + "]"
		}
		lines = append(lines, description)
	}
	lines = append(lines, "", "Config files:")
	for _, file := range report.ConfigFiles {
		lines = append(lines, "  "+file)
	}
	lines = append(lines, "")
	lines = append(lines,
		"Caps: index "+storage.FormatStorageBytes(report.Limits.IndexMaxBytes)+
			" ("+string(report.LimitSources.Index)+"), cache "+
			storage.FormatStorageBytes(report.Limits.CacheMaxBytes)+
			" ("+string(report.LimitSources.Cache)+")",
	)
	lines = append(lines,
		`Change caps in settings.json: "storage": { "indexMaxBytes": ..., "cacheMaxBytes": ... } `+
			"or TNT_INDEX_MAX_BYTES / TNT_CACHE_MAX_BYTES.",
	)
	if len(report.Warnings) > 0 {
		lines = append(lines, "", "Warnings:")
		for _, warning := range report.Warnings {
			lines = append(lines, "  - "+warning)
		}
	}
	lines = append(lines, "")
	lines = append(lines,
		"Delete categories with: tnt storage --clean <sessions,index,cache,logs,models,plugins,config|all>",
	)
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
		return nil, "no categories named for --clean"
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
			return nil, fmt.Sprintf("unknown storage category: %s (expected %s)", token, strings.Join(categoryIDs, ", "))
		}
		var definition *storage.StorageCategoryDef
		for i := range storage.StorageCategories {
			if string(storage.StorageCategories[i].ID) == token {
				definition = &storage.StorageCategories[i]
				break
			}
		}
		if definition == nil || !definition.Deletable {
			return nil, fmt.Sprintf("storage category %q cannot be deleted here", token)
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
			write("\nRefusing to delete " + selectionText + " without confirmation: " +
				"stdin is not a TTY. Re-run with --yes to delete it.")
			return outcome, nil
		}
		write(FormatStorageReport(report))
		ask := options.Confirm
		if ask == nil {
			ask = promptLine
		}
		answer, err := ask("\nDelete " + selectionText + " (" + storage.FormatStorageBytes(selectedBytes) + ")? [y/N] ")
		if err != nil {
			return outcome, err
		}
		if !yesAnswerPattern.MatchString(strings.TrimSpace(answer)) {
			outcome.NeedsConfirmation = true
			write("Aborted; nothing was changed.")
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
	write(fmt.Sprintf("Deleted %s: %s freed; now %s total.",
		strings.Join(idParts, ", "),
		storage.FormatStorageBytes(result.FreedBytes),
		storage.FormatStorageBytes(after.TotalBytes),
	))
	for _, deleteError := range result.Errors {
		write("  error: " + deleteError.Path + ": " + deleteError.Message)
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
			message := fmt.Sprintf("Storage caps: removed %d entr(ies), freed %s.", len(report.Actions), storage.FormatStorageBytes(report.FreedBytes))
			if report.Degraded {
				message += " The code index was dropped and needs reindexing."
			}
			message += " Raise storage.indexMaxBytes / storage.cacheMaxBytes in settings.json to keep more."
			coreutil.SessionLog.Info(message)
		}
		for _, warning := range report.Warnings {
			coreutil.SessionLog.Warn("Storage caps: " + warning)
		}
	}()
}

// MigrateStorageLayout 把旧版散落的状态路径一次性迁移到规范布局。
func MigrateStorageLayout() {
	// 尽力而为：迁移失败时读取方仍可退回旧路径。
	storage.MigrateLegacyStorage(coreutil.GetTntGlobalPath())
}
