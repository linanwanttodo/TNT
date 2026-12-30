// `tnt doctor` 的数据部分：测量状态目录并构造文本与 `--json` 共用的一份报告。
// 全程只读——索引数据库以只读方式打开，这里不写任何东西。
//
// 来源：extensions/cli/src/commands/doctorReport.ts
package commands

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"

	_ "modernc.org/sqlite"
)

// doctorKnownDirs 是报告里固定列出的状态目录。
var doctorKnownDirs = []string{
	"sessions",
	"index",
	"dev_data",
	"logs",
	"plugins",
	"trash",
	"attachments",
}

// DoctorDirEntry 是一个状态目录的统计行。
type DoctorDirEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Present   bool   `json:"present"`
	SizeBytes int64  `json:"sizeBytes"`
	FileCount int    `json:"fileCount"`
}

// DoctorOrphanEstimate 是索引里疑似孤儿行的估计。
type DoctorOrphanEstimate struct {
	DanglingChunkTags int `json:"danglingChunkTags"`
	DuplicateChunks   int `json:"duplicateChunks"`
}

// DoctorIndexReport 是索引数据库的只读统计。
type DoctorIndexReport struct {
	Present        bool                  `json:"present"`
	SQLiteBytes    int64                 `json:"sqliteBytes"`
	WALBytes       int64                 `json:"walBytes"`
	Tables         map[string]int        `json:"tables,omitempty"`
	OrphanEstimate *DoctorOrphanEstimate `json:"orphanEstimate,omitempty"`
	// ReclaimableBytes 是 SQLite 可通过 VACUUM 回收的字节（freelist 页）。
	ReclaimableBytes *int64 `json:"reclaimableBytes,omitempty"`
	Note             string `json:"note,omitempty"`
}

// DoctorLargestSession 是最大的几个会话之一。
type DoctorLargestSession struct {
	ID        string           `json:"id"`
	Kind      util.SessionKind `json:"kind"`
	Path      string           `json:"path"`
	SizeBytes int64            `json:"sizeBytes"`
	UpdatedAt string           `json:"updatedAt"`
	Title     string           `json:"title,omitempty"`
}

// DoctorOversizeSession 是超过单会话阈值的会话。
type DoctorOversizeSession struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
}

// DoctorSessionsReport 是会话的汇总段。
type DoctorSessionsReport struct {
	Count      int                     `json:"count"`
	TotalBytes int64                   `json:"totalBytes"`
	Largest    []DoctorLargestSession  `json:"largest"`
	Oversize   []DoctorOversizeSession `json:"oversize"`
}

// DoctorTrashReport 是回收站的汇总段。
type DoctorTrashReport struct {
	Entries    int   `json:"entries"`
	TotalBytes int64 `json:"totalBytes"`
}

// DoctorWouldRemoveSession 是清理会移除的会话。
type DoctorWouldRemoveSession struct {
	ID        string                    `json:"id"`
	SizeBytes int64                     `json:"sizeBytes"`
	Reason    util.SessionRemovalReason `json:"reason"`
}

// DoctorWouldRemoveTrash 是清理会删除的回收站条目。
type DoctorWouldRemoveTrash struct {
	Path      string                  `json:"path"`
	SizeBytes int64                   `json:"sizeBytes"`
	Reason    util.TrashRemovalReason `json:"reason"`
}

// DoctorRetentionReport 是保留策略段。
type DoctorRetentionReport struct {
	Enabled             bool                       `json:"enabled"`
	Source              string                     `json:"source"`
	Policy              util.RetentionPolicy       `json:"policy"`
	WouldRemoveSessions []DoctorWouldRemoveSession `json:"wouldRemoveSessions"`
	WouldRemoveTrash    []DoctorWouldRemoveTrash   `json:"wouldRemoveTrash"`
}

// DoctorReport 是 `tnt doctor` 的完整报告。
type DoctorReport struct {
	Root            string                 `json:"root"`
	GeneratedAt     string                 `json:"generatedAt"`
	TotalBytes      int64                  `json:"totalBytes"`
	Directories     []DoctorDirEntry       `json:"directories"`
	RootFilesBytes  int64                  `json:"rootFilesBytes"`
	Sessions        DoctorSessionsReport   `json:"sessions"`
	Index           DoctorIndexReport      `json:"index"`
	Trash           DoctorTrashReport      `json:"trash"`
	Retention       DoctorRetentionReport  `json:"retention"`
	Hooks           []util.PruneHookReport `json:"hooks"`
	Recommendations []string               `json:"recommendations"`
}

// FormatBytes 把字节数渲染成人类可读的单位。
func FormatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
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
	rendered := ""
	if value >= 100 || value == math.Trunc(value) {
		rendered = fmt.Sprintf("%.0f", value)
	} else {
		rendered = fmt.Sprintf("%.1f", value)
	}
	return rendered + " " + unit
}

func doctorFileSize(target string) int64 {
	info, err := os.Lstat(target)
	if err != nil {
		return 0
	}
	return info.Size()
}

func formatISOMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// collectIndexReport 只读统计 index.sqlite；任何失败都退化为体积加一条注释。
func collectIndexReport(root string) DoctorIndexReport {
	sqlitePath := filepath.Join(root, "index", "index.sqlite")
	_, statErr := os.Stat(sqlitePath)
	report := DoctorIndexReport{
		Present:     statErr == nil,
		SQLiteBytes: doctorFileSize(sqlitePath),
		WALBytes:    doctorFileSize(sqlitePath + "-wal"),
	}
	if !report.Present {
		return report
	}

	db, err := sql.Open("sqlite", "file:"+sqlitePath+"?mode=ro")
	if err != nil {
		report.Note = fmt.Sprintf("index database not readable read-only: %v", err)
		return report
	}
	defer func() {
		// 报告返回前关闭句柄：Windows 上仍打开的 sqlite 文件会让目录删不掉。
		_ = db.Close()
	}()

	tableRows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		report.Note = fmt.Sprintf("index database not readable read-only: %v", err)
		return report
	}
	tables := map[string]struct{}{}
	for tableRows.Next() {
		var name string
		if scanErr := tableRows.Scan(&name); scanErr == nil {
			tables[name] = struct{}{}
		}
	}
	_ = tableRows.Close()

	report.Tables = map[string]int{}
	for _, table := range []string{"chunks", "chunk_tags", "lance_db_cache", "code_snippets"} {
		if _, exists := tables[table]; !exists {
			continue
		}
		var count int
		if queryErr := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) AS n FROM "%s"`, table)).Scan(&count); queryErr == nil {
			report.Tables[table] = count
		}
	}
	if _, hasChunks := tables["chunks"]; hasChunks {
		if _, hasTags := tables["chunk_tags"]; hasTags {
			var dangling, duplicates int
			if queryErr := db.QueryRow(
				"SELECT COUNT(*) AS n FROM chunk_tags WHERE chunkId NOT IN (SELECT id FROM chunks)",
			).Scan(&dangling); queryErr == nil {
				if queryErr := db.QueryRow(
					"SELECT COALESCE(SUM(n - 1), 0) AS n FROM " +
						"(SELECT COUNT(*) AS n FROM chunks GROUP BY cacheKey, idx HAVING COUNT(*) > 1)",
				).Scan(&duplicates); queryErr == nil {
					report.OrphanEstimate = &DoctorOrphanEstimate{
						DanglingChunkTags: dangling,
						DuplicateChunks:   duplicates,
					}
				}
			}
		}
	}
	var pageSize, freelist int64
	if queryErr := db.QueryRow("PRAGMA page_size").Scan(&pageSize); queryErr == nil {
		if queryErr := db.QueryRow("PRAGMA freelist_count").Scan(&freelist); queryErr == nil {
			if pageSize > 0 {
				reclaimable := pageSize * freelist
				report.ReclaimableBytes = &reclaimable
			}
		}
	}
	return report
}

// CollectDoctorReport 测量状态目录并构造报告；now 为毫秒时间戳。
func CollectDoctorReport(root string, now int64) DoctorReport {
	resolved := util.ResolveRetention(nil, util.ReadRetentionSettings(root))
	policy := resolved.Policy

	topLevel, err := os.ReadDir(root)
	if err != nil {
		topLevel = nil
	}
	directories := []DoctorDirEntry{}
	var rootFilesBytes int64
	seen := map[string]struct{}{}
	measureEntry := func(name string) DoctorDirEntry {
		full := filepath.Join(root, name)
		present := false
		if info, statErr := os.Lstat(full); statErr == nil && info.IsDir() {
			present = true
		}
		if !present {
			return DoctorDirEntry{Name: name, Path: full, Present: false, SizeBytes: 0, FileCount: 0}
		}
		measure := util.MeasureTree(full)
		return DoctorDirEntry{
			Name:      name,
			Path:      full,
			Present:   true,
			SizeBytes: measure.SizeBytes,
			FileCount: measure.FileCount,
		}
	}
	for _, name := range doctorKnownDirs {
		seen[name] = struct{}{}
		directories = append(directories, measureEntry(name))
	}
	others := []DoctorDirEntry{}
	for _, entry := range topLevel {
		name := entry.Name()
		if _, ok := seen[name]; ok {
			continue
		}
		full := filepath.Join(root, name)
		info, statErr := os.Lstat(full)
		if statErr != nil {
			continue
		}
		if info.IsDir() {
			others = append(others, measureEntry(name))
		} else {
			rootFilesBytes += info.Size()
		}
	}
	sort.SliceStable(others, func(i, j int) bool { return others[i].SizeBytes > others[j].SizeBytes })
	directories = append(directories, others...)

	sessions := util.ScanSessions(root, util.ScanOptions{
		Now:            now,
		ActiveWindowMs: policy.ActiveWindowMs,
	})
	sessionPlan := util.PlanSessionRetention(sessions, policy, now, nil)
	trashEntries := util.ScanTrash(root)
	trashPlan := util.PlanTrashRetention(trashEntries, policy, now)
	index := collectIndexReport(root)

	hookContext := util.PruneHookContext{Root: root, Policy: policy, Now: now, DryRun: true}
	hooks := []util.PruneHookReport{}
	hookList := []util.RetentionPruneHook{util.AttachmentsPruneHook}
	for _, hook := range util.RegisteredPruneHooks() {
		if hook.Name != "attachments" {
			hookList = append(hookList, hook)
		}
	}
	for _, hook := range hookList {
		report, scanErr := hook.Scan(hookContext)
		if scanErr != nil {
			hooks = append(hooks, util.PruneHookReport{
				Name: hook.Name,
				Note: fmt.Sprintf("scan failed: %v", scanErr),
			})
			continue
		}
		hooks = append(hooks, report)
	}

	largestSessions := append([]util.SessionEntry(nil), sessions...)
	sort.SliceStable(largestSessions, func(i, j int) bool {
		return largestSessions[i].SizeBytes > largestSessions[j].SizeBytes
	})
	if len(largestSessions) > 5 {
		largestSessions = largestSessions[:5]
	}
	largest := make([]DoctorLargestSession, 0, len(largestSessions))
	for _, entry := range largestSessions {
		largest = append(largest, DoctorLargestSession{
			ID:        entry.ID,
			Kind:      entry.Kind,
			Path:      entry.Path,
			SizeBytes: entry.SizeBytes,
			UpdatedAt: formatISOMillis(entry.UpdatedAtMs),
			Title:     entry.Title,
		})
	}
	oversize := make([]DoctorOversizeSession, 0, len(sessionPlan.Oversize))
	for _, entry := range sessionPlan.Oversize {
		oversize = append(oversize, DoctorOversizeSession{
			ID:        entry.ID,
			Path:      entry.Path,
			SizeBytes: entry.SizeBytes,
		})
	}
	wouldRemoveSessions := make([]DoctorWouldRemoveSession, 0, len(sessionPlan.Remove))
	for _, item := range sessionPlan.Remove {
		wouldRemoveSessions = append(wouldRemoveSessions, DoctorWouldRemoveSession{
			ID:        item.Entry.ID,
			SizeBytes: item.Entry.SizeBytes,
			Reason:    item.Reason,
		})
	}
	wouldRemoveTrash := make([]DoctorWouldRemoveTrash, 0, len(trashPlan.Remove))
	for _, item := range trashPlan.Remove {
		wouldRemoveTrash = append(wouldRemoveTrash, DoctorWouldRemoveTrash{
			Path:      item.Entry.Path,
			SizeBytes: item.Entry.SizeBytes,
			Reason:    item.Reason,
		})
	}

	var totalBytes int64
	for _, dir := range directories {
		totalBytes += dir.SizeBytes
	}
	totalBytes += rootFilesBytes

	report := DoctorReport{
		Root:           root,
		GeneratedAt:    formatISOMillis(now),
		TotalBytes:     totalBytes,
		Directories:    directories,
		RootFilesBytes: rootFilesBytes,
		Sessions: DoctorSessionsReport{
			Count:      len(sessions),
			TotalBytes: sessionPlan.TotalBytes,
			Largest:    largest,
			Oversize:   oversize,
		},
		Index: index,
		Trash: DoctorTrashReport{
			Entries:    len(trashEntries),
			TotalBytes: trashPlan.TotalBytes,
		},
		Retention: DoctorRetentionReport{
			Enabled:             resolved.Enabled,
			Source:              resolved.Source,
			Policy:              policy,
			WouldRemoveSessions: wouldRemoveSessions,
			WouldRemoveTrash:    wouldRemoveTrash,
		},
		Hooks:           hooks,
		Recommendations: []string{},
	}
	report.Recommendations = buildDoctorRecommendations(report)
	return report
}

func buildDoctorRecommendations(report DoctorReport) []string {
	out := []string{}
	policy := report.Retention.Policy
	findDir := func(name string) *DoctorDirEntry {
		for index := range report.Directories {
			if report.Directories[index].Name == name {
				return &report.Directories[index]
			}
		}
		return nil
	}
	findHook := func(name string) *util.PruneHookReport {
		for index := range report.Hooks {
			if report.Hooks[index].Name == name {
				return &report.Hooks[index]
			}
		}
		return nil
	}

	if !report.Retention.Enabled {
		out = append(out,
			fmt.Sprintf("Automatic retention is off (%s); sessions ", report.Retention.Source)+
				"and trash will grow until `tnt doctor --clean` is run by hand.")
	}
	expiredSessions := len(report.Retention.WouldRemoveSessions)
	if expiredSessions > 0 {
		var bytes int64
		for _, session := range report.Retention.WouldRemoveSessions {
			bytes += session.SizeBytes
		}
		out = append(out,
			fmt.Sprintf("%d session(s) (%s) are past the ", expiredSessions, FormatBytes(bytes))+
				"retention limits; `tnt doctor --clean` moves them to the trash.")
	}
	if report.Sessions.TotalBytes > policy.SessionMaxTotalBytes {
		out = append(out,
			fmt.Sprintf("Sessions total %s, over the ", FormatBytes(report.Sessions.TotalBytes))+
				fmt.Sprintf("%s cap; active sessions ", FormatBytes(policy.SessionMaxTotalBytes))+
				"are kept regardless, so this converges as they go idle.")
	}
	for _, oversize := range report.Sessions.Oversize {
		out = append(out,
			fmt.Sprintf("Session %s is %s, over ", oversize.ID, FormatBytes(oversize.SizeBytes))+
				fmt.Sprintf("the %s single-session ", FormatBytes(policy.SessionOversizeBytes))+
				"threshold. Compaction shrinks the visible history but does not "+
				"yet rewrite the transcript, so the file will not shrink until "+
				"transcript rewrite lands; deleting the session is the only "+
				"reclaim today.")
	}
	if len(report.Retention.WouldRemoveTrash) > 0 {
		var bytes int64
		for _, entry := range report.Retention.WouldRemoveTrash {
			bytes += entry.SizeBytes
		}
		out = append(out,
			fmt.Sprintf("%d trash entr(ies) ", len(report.Retention.WouldRemoveTrash))+
				fmt.Sprintf("(%s) are past the trash limits and would be ", FormatBytes(bytes))+
				"deleted by `tnt doctor --clean`.")
	}
	devData := findDir("dev_data")
	if devData != nil && devData.Present && devData.SizeBytes > 100*1024*1024 {
		out = append(out,
			fmt.Sprintf("dev_data is %s; event logs there ", FormatBytes(devData.SizeBytes))+
				"are not covered by retention.")
	}
	if orphans := report.Index.OrphanEstimate; orphans != nil && orphans.DanglingChunkTags+orphans.DuplicateChunks > 0 {
		out = append(out,
			fmt.Sprintf("Index looks like it holds ~%d orphaned row(s) (%d dangling chunk tags, ",
				orphans.DanglingChunkTags+orphans.DuplicateChunks, orphans.DanglingChunkTags)+
				fmt.Sprintf("%d duplicate chunks); a force reindex ", orphans.DuplicateChunks)+
				"rebuilds it clean.")
	}
	if report.Index.ReclaimableBytes != nil && *report.Index.ReclaimableBytes > 16*1024*1024 {
		out = append(out,
			fmt.Sprintf("Index database has %s ", FormatBytes(*report.Index.ReclaimableBytes))+
				"of free pages a VACUUM or force reindex would reclaim.")
	}
	if attachments := findHook("attachments"); attachments != nil && attachments.ExpiredCount != nil && *attachments.ExpiredCount > 0 {
		expiredBytes := int64(0)
		if attachments.ExpiredBytes != nil {
			expiredBytes = *attachments.ExpiredBytes
		}
		suffix := "."
		if attachments.Note != "" {
			suffix = "; " + attachments.Note + "."
		}
		out = append(out,
			fmt.Sprintf("%d attachment file(s) ", *attachments.ExpiredCount)+
				fmt.Sprintf("(%s) are past the ", FormatBytes(expiredBytes))+
				"attachment age limit"+suffix)
	}
	if len(out) == 0 {
		out = append(out, "Nothing to clean up; the state directory is within limits.")
	}
	return out
}
