// /memory 中作用于单条记忆或整合的子命令：toggle、remove、undo、consolidate、prune。
// 与主处理器分文件：主处理器已在上限边缘，每个子命令都是带自己状态的一个回答。
//
// 来源：extensions/cli/src/ui/commands/handlers/managementMemoryEntries.ts
package handlers

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	climemory "github.com/linanwanttodo/TNT/internal/cli/memory"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/memory"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

var memorySlugPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func activeTeamName() string {
	defer func() { _ = recover() }()
	return session.GetSessionActiveTeam()
}

// ToggleAutoConsolidation 处理 /memory auto [on|off]。
func ToggleAutoConsolidation(mode string) SlashCommandResult {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	if normalized != "on" && normalized != "off" {
		stateKey := "memory.stateOff"
		if utils.IsMemoryAutoEnabled() {
			stateKey = "memory.stateOn"
		}
		return SlashCommandResult{
			Output:    i18n.T("memory.autoState", map[string]any{"state": i18n.T(stateKey, nil)}),
			LocalOnly: true,
		}
	}
	utils.SetMemoryAutoEnabled(normalized == "on")
	key := "memory.autoOff"
	if normalized == "on" {
		key = "memory.autoOn"
	}
	return SlashCommandResult{Output: i18n.T(key, nil), LocalOnly: true}
}

// ToggleModelDistillation 处理 /memory model [on|off]。
func ToggleModelDistillation(mode string) SlashCommandResult {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	if normalized != "on" && normalized != "off" {
		stateKey := "memory.stateOff"
		if utils.IsMemoryModelEnabled() {
			stateKey = "memory.stateOn"
		}
		return SlashCommandResult{
			Output:    i18n.T("memory.modelState", map[string]any{"state": i18n.T(stateKey, nil)}),
			LocalOnly: true,
		}
	}
	utils.SetMemoryModelEnabled(normalized == "on")
	if normalized == "on" {
		return SlashCommandResult{
			Output:    i18n.T("memory.modelOn", map[string]any{"limit": utils.MemoryModelDailyLimit()}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{Output: i18n.T("memory.modelOff", nil), LocalOnly: true}
}

// memoryBySlug 按 slug 查找记忆（启用的、禁用的都算）：查找直接读目录而不是活跃集，
// 因为过期被禁用的记忆正是 `/memory enable` 需要找回来的。
func memoryBySlug(deps ManagementDeps, slug string) *memory.MemoryHeader {
	if !memorySlugPattern.MatchString(slug) || slug == "." || slug == ".." {
		return nil
	}
	activeTeam := activeTeamName()
	options := memory.MemoryLocationOptions{
		Home: util.Env.ContinueHome(),
		Cwd:  CwdOf(deps),
	}
	if activeTeam != "" {
		options.ActiveTeam = activeTeam
	}
	for _, location := range memory.MemoryLocations(options) {
		filePath := filepath.Join(location.Dir, slug+".md")
		stat, err := os.Stat(filePath)
		if err != nil || !stat.Mode().IsRegular() {
			continue
		}
		return &memory.MemoryHeader{
			Slug:        slug,
			FilePath:    filePath,
			Scope:       location.Scope,
			Team:        location.Team,
			Type:        memory.MemoryHeaderType("legacy"),
			Description: "",
			Tags:        []string{},
			Updated:     memory.TodayIso(time.Now()),
			Supersedes:  []string{},
			MtimeMs:     0,
			Bytes:       0,
		}
	}
	return nil
}

// RemoveMemoryEntry 处理 /memory remove <slug>。
func RemoveMemoryEntry(args []string, deps ManagementDeps) SlashCommandResult {
	slug := ""
	if len(args) > 0 {
		slug = strings.TrimSpace(args[0])
	}
	var header *memory.MemoryHeader
	if slug != "" {
		header = memoryBySlug(deps, slug)
	}
	if header == nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.removeUnknown", map[string]any{"slug": slug}),
			LocalOnly: true,
		}
	}
	target, ok := memory.ArchiveMemoryFile(*header)
	if ok {
		return SlashCommandResult{
			Output:    i18n.T("memory.removed", map[string]any{"slug": slug, "target": target}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{
		Output:    i18n.T("memory.archiveFailed", map[string]any{"file": header.FilePath, "reason": "remove"}),
		LocalOnly: true,
	}
}

// ToggleMemoryEntry 处理 /memory enable|disable <slug>。
func ToggleMemoryEntry(args []string, deps ManagementDeps, disabled bool) SlashCommandResult {
	slug := ""
	if len(args) > 0 {
		slug = strings.TrimSpace(args[0])
	}
	var header *memory.MemoryHeader
	if slug != "" {
		header = memoryBySlug(deps, slug)
	}
	if header == nil {
		return SlashCommandResult{
			Output:    i18n.T("memory.removeUnknown", map[string]any{"slug": slug}),
			LocalOnly: true,
		}
	}
	updated := memory.SetMemoryDisabled(*header, disabled, memory.TodayIso(time.Now()))
	if updated == "" {
		return SlashCommandResult{
			Output:    i18n.T("memory.entryToggleFailed", map[string]any{"file": header.FilePath}),
			LocalOnly: true,
		}
	}
	key := "memory.entryEnabled"
	if disabled {
		key = "memory.entryDisabled"
	}
	return SlashCommandResult{
		Output:    i18n.T(key, map[string]any{"slug": slug}),
		LocalOnly: true,
	}
}

// UndoMemoryConsolidation 处理 /memory undo。
func UndoMemoryConsolidation() SlashCommandResult {
	run := memory.UndoLastConsolidation(memory.ConsolidationStateFile(util.Env.ContinueHome()))
	if run == nil {
		return SlashCommandResult{Output: i18n.T("memory.undoNone", nil), LocalOnly: true}
	}
	restored := 0
	for _, write := range run.Writes {
		if write.Action == memory.PlannedActionUpdate && write.Previous != nil {
			restored++
		}
	}
	return SlashCommandResult{
		Output: i18n.T("memory.undoDone", map[string]any{
			"removed":  len(run.Writes) - restored,
			"restored": restored,
		}),
		LocalOnly: true,
	}
}

// ConsolidateMemoryCommand 处理 /memory consolidate。
func ConsolidateMemoryCommand(deps ManagementDeps) SlashCommandResult {
	summary := climemory.ConsolidateMemoryNow(context.Background(), &climemory.ConsolidateMemoryNowOptions{
		Cwd: CwdOf(deps),
	})
	if summary == nil {
		return SlashCommandResult{Output: i18n.T("memory.consolidateUnavailable", nil), LocalOnly: true}
	}
	if len(summary.Runs) == 0 {
		return SlashCommandResult{Output: i18n.T("memory.consolidateNone", nil), LocalOnly: true}
	}
	return SlashCommandResult{
		Output: i18n.T("memory.consolidateDone", map[string]any{
			"added":      summary.Added,
			"updated":    summary.Updated,
			"superseded": summary.Superseded,
			"skipped":    summary.Skipped,
		}),
		LocalOnly: true,
	}
}

// PruneMemoryEntries 处理 /memory prune [--dry-run]。
func PruneMemoryEntries(args []string, deps ManagementDeps) SlashCommandResult {
	dryRun := false
	for _, arg := range args {
		if arg == "--dry-run" {
			dryRun = true
		}
	}
	today := memory.TodayIso(time.Now())
	activeTeam := activeTeamName()
	options := memory.MemoryLocationOptions{
		Home: util.Env.ContinueHome(),
		Cwd:  CwdOf(deps),
	}
	if activeTeam != "" {
		options.ActiveTeam = activeTeam
	}
	locations := memory.MemoryLocations(options)

	lines := []string{}
	for _, location := range locations {
		if _, err := os.Stat(location.Dir); err != nil {
			continue
		}
		scanned := memory.ScanMemoryDirs([]memory.MemoryLocation{location}, memory.ScanOptions{Today: today})
		for _, entry := range scanned.Archived {
			reason := string(entry.Reason)
			if dryRun {
				lines = append(lines, i18n.T("memory.wouldArchive", map[string]any{
					"file":   entry.Header.FilePath,
					"reason": reason,
				}))
				continue
			}
			target, ok := memory.ArchiveMemoryFile(entry.Header)
			if ok {
				lines = append(lines, i18n.T("memory.archived", map[string]any{
					"file":   entry.Header.FilePath,
					"reason": reason,
					"target": target,
				}))
			} else {
				lines = append(lines, i18n.T("memory.archiveFailed", map[string]any{
					"file":   entry.Header.FilePath,
					"reason": reason,
				}))
			}
		}
	}

	if len(lines) == 0 {
		return SlashCommandResult{Output: i18n.T("memory.nothingToPrune", nil), LocalOnly: true}
	}
	headerKey := "memory.pruned"
	if dryRun {
		headerKey = "memory.dryRun"
	}
	out := []string{i18n.T(headerKey, nil)}
	out = append(out, lines...)
	return SlashCommandResult{Output: strings.Join(out, "\n"), LocalOnly: true}
}
