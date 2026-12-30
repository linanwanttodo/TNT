// 索引磁盘治理：清理过期 LanceDB 表、回收超限空间、清理孤儿 SQLite 行并 VACUUM。
// 来源：core/indexing/indexMaintenance.ts
package indexing

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 索引治理常量。
const (
	MAX_INDEX_BYTES               int64 = 2 * 1024 * 1024 * 1024
	STALE_INDEX_TTL_MS            int64 = 30 * 24 * 60 * 60 * 1000
	INDEX_MAINTENANCE_INTERVAL_MS int64 = 7 * 24 * 60 * 60 * 1000
	VACUUM_FREELIST_RATIO               = 0.25
	markerFilename                      = ".index-maintenance.json"
	lanceDirname                        = "lancedb"
)

var byteSizeRe = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(b|kib|kb|mib|mb|gib|gb)?$`)

// parseByteSize 解析如 "2gb" 的正字节数；无法解析返回 (0,false)。
func parseByteSize(value string) (int64, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	match := byteSizeRe.FindStringSubmatch(trimmed)
	if match == nil {
		return 0, false
	}
	amount, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	var factor int64 = 1
	switch strings.ToLower(match[2]) {
	case "kib", "kb":
		factor = 1024
	case "mib", "mb":
		factor = 1024 * 1024
	case "gib", "gb":
		factor = 1024 * 1024 * 1024
	}
	bytes := int64(math.Floor(amount * float64(factor)))
	if bytes <= 0 {
		return 0, false
	}
	return bytes, true
}

func envMap() map[string]string {
	result := map[string]string{}
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			result[entry[:idx]] = entry[idx+1:]
		}
	}
	return result
}

// ResolveIndexMaxBytes 读取 TNT_INDEX_MAX_BYTES，否则用默认硬上限。
func ResolveIndexMaxBytes(env map[string]string) int64 {
	if env == nil {
		env = envMap()
	}
	if parsed, ok := parseByteSize(env["TNT_INDEX_MAX_BYTES"]); ok {
		return parsed
	}
	return MAX_INDEX_BYTES
}

// ResolveIndexTtlMs 读取 TNT_INDEX_TTL_DAYS（天），否则用默认 30 天。
func ResolveIndexTtlMs(env map[string]string) int64 {
	if env == nil {
		env = envMap()
	}
	days := util.ParseEnvNumber(env["TNT_INDEX_TTL_DAYS"], int(STALE_INDEX_TTL_MS/(24*60*60*1000)))
	return int64(days) * 24 * 60 * 60 * 1000
}

// FormatIndexBytes 把字节数格式化为人类可读形式。
func FormatIndexBytes(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// MeasureIndexDirBytes 递归测量索引目录字节数；目录不存在返回 0。
func MeasureIndexDirBytes(indexDir string) (int64, error) {
	if !pathExists(indexDir) {
		return 0, nil
	}
	size, _ := measureTree(indexDir)
	return size, nil
}

// ActiveTag 是正在使用的 (dir, branch) 标签对。
type ActiveTag struct {
	Directory string
	Branch    string
}

// IndexMaintenanceOptions 是治理选项。
type IndexMaintenanceOptions struct {
	IndexDir               string
	Now                    int64
	MaxBytes               *int64
	TtlMs                  *int64
	ActiveTableNames       []string
	ProtectedTablePrefixes []string
	ActiveTags             []ActiveTag
	DB                     *sql.DB
	LastVacuumAt           *int64
}

// IndexMaintenanceReport 是治理结果。
type IndexMaintenanceReport struct {
	TotalBytesBefore     int64    `json:"totalBytesBefore"`
	TotalBytesAfter      int64    `json:"totalBytesAfter"`
	RemovedTables        []string `json:"removedTables"`
	RemovedStaleTagPairs int      `json:"removedStaleTagPairs"`
	Vacuumed             bool     `json:"vacuumed"`
	OverCap              bool     `json:"overCap"`
}

type lanceTableInfo struct {
	name          string
	dirPath       string
	sizeBytes     int64
	newestMtimeMs int64
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// measureTree 递归统计大小与最新 mtime；符号链接计数但不跟随。
func measureTree(root string) (int64, int64) {
	var sizeBytes int64
	var newestMtimeMs int64
	stack := []string{root}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		info, err := os.Lstat(current)
		if err != nil {
			continue
		}
		if mtime := info.ModTime().UnixMilli(); mtime > newestMtimeMs {
			newestMtimeMs = mtime
		}
		if info.IsDir() {
			entries, err := os.ReadDir(current)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				stack = append(stack, filepath.Join(current, entry.Name()))
			}
		} else {
			sizeBytes += info.Size()
		}
	}
	return sizeBytes, newestMtimeMs
}

func listLanceTables(indexDir string) []lanceTableInfo {
	lanceDir := filepath.Join(indexDir, lanceDirname)
	lanceInfo, err := os.Lstat(lanceDir)
	if err != nil || lanceInfo.Mode()&os.ModeSymlink != 0 || !lanceInfo.IsDir() {
		return nil
	}
	realIndexDir, err := filepath.EvalSymlinks(indexDir)
	if err != nil {
		return nil
	}
	realLanceDir, err := filepath.EvalSymlinks(lanceDir)
	if err != nil {
		return nil
	}
	inside := func(candidate string) bool {
		return candidate == realIndexDir || strings.HasPrefix(candidate, realIndexDir+string(filepath.Separator))
	}
	if !inside(realLanceDir) {
		return nil
	}
	entries, err := os.ReadDir(lanceDir)
	if err != nil {
		return nil
	}
	tables := []lanceTableInfo{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".lance") {
			continue
		}
		dirPath := filepath.Join(lanceDir, entry.Name())
		info, err := os.Lstat(dirPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		resolved, err := filepath.EvalSymlinks(dirPath)
		if err != nil || !inside(resolved) || resolved == realLanceDir {
			continue
		}
		size, newest := measureTree(dirPath)
		tables = append(tables, lanceTableInfo{
			name:          strings.TrimSuffix(entry.Name(), ".lance"),
			dirPath:       dirPath,
			sizeBytes:     size,
			newestMtimeMs: newest,
		})
	}
	return tables
}

func existingTables(ctx context.Context, db *sql.DB) map[string]bool {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type IN ('table', 'view')")
	if err != nil {
		return map[string]bool{}
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tables[name] = true
		}
	}
	return tables
}

func cleanSqlite(ctx context.Context, db *sql.DB, cutoffMs int64, activeTags []ActiveTag, lanceTableRemoved bool) (int, error) {
	tables := existingTables(ctx, db)
	activePair := func(dir, branch string) bool {
		for _, tag := range activeTags {
			if tag.Directory == dir && tag.Branch == branch {
				return true
			}
		}
		return false
	}

	removedStaleTagPairs := 0
	err := RunInTransaction(ctx, db, func(ctx context.Context) error {
		if tables["tag_catalog"] {
			rows, err := queryInCtx(ctx, db,
				`SELECT dir, branch, MAX(lastUpdated) AS newest
         FROM tag_catalog GROUP BY dir, branch`)
			if err != nil {
				return err
			}
			type pairRow struct {
				dir    string
				branch string
				newest int64
			}
			pairs := []pairRow{}
			for rows.Next() {
				var row pairRow
				if err := rows.Scan(&row.dir, &row.branch, &row.newest); err != nil {
					rows.Close()
					return err
				}
				pairs = append(pairs, row)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, pair := range pairs {
				if pair.newest >= cutoffMs || activePair(pair.dir, pair.branch) {
					continue
				}
				removedStaleTagPairs++
				if _, err := execInCtx(ctx, db, "DELETE FROM tag_catalog WHERE dir = ? AND branch = ?", pair.dir, pair.branch); err != nil {
					return err
				}
				if tables["global_cache"] {
					if _, err := execInCtx(ctx, db, "DELETE FROM global_cache WHERE dir = ? AND branch = ?", pair.dir, pair.branch); err != nil {
						return err
					}
				}
				if tables["chunk_tags"] {
					if _, err := execInCtx(ctx, db, "DELETE FROM chunk_tags WHERE tag = ?",
						TagToString(core.IndexTag{BranchAndDir: core.BranchAndDir{Directory: pair.dir, Branch: pair.branch}, ArtifactID: "chunks"}),
					); err != nil {
						return err
					}
				}
				if tables["code_snippets_tags"] {
					if _, err := execInCtx(ctx, db, "DELETE FROM code_snippets_tags WHERE tag = ?",
						TagToString(core.IndexTag{BranchAndDir: core.BranchAndDir{Directory: pair.dir, Branch: pair.branch}, ArtifactID: "codeSnippets"}),
					); err != nil {
						return err
					}
				}
			}

			if lanceTableRemoved {
				rows, err := queryInCtx(ctx, db,
					`SELECT DISTINCT dir, branch FROM tag_catalog
           WHERE artifactId LIKE 'vectordb::%'`)
				if err != nil {
					return err
				}
				type pairKey struct{ dir, branch string }
				pairs := []pairKey{}
				for rows.Next() {
					var key pairKey
					if err := rows.Scan(&key.dir, &key.branch); err != nil {
						rows.Close()
						return err
					}
					pairs = append(pairs, key)
				}
				rows.Close()
				for _, key := range pairs {
					if activePair(key.dir, key.branch) {
						continue
					}
					if _, err := execInCtx(ctx, db,
						`DELETE FROM tag_catalog
             WHERE dir = ? AND branch = ? AND artifactId LIKE 'vectordb::%'`,
						key.dir, key.branch,
					); err != nil {
						return err
					}
					if tables["global_cache"] {
						if _, err := execInCtx(ctx, db,
							`DELETE FROM global_cache
               WHERE dir = ? AND branch = ? AND artifactId LIKE 'vectordb::%'`,
							key.dir, key.branch,
						); err != nil {
							return err
						}
					}
				}
			}
		}

		if tables["chunks"] && tables["chunk_tags"] {
			if tables["fts_metadata"] {
				if tables["fts"] {
					if _, err := execInCtx(ctx, db,
						`DELETE FROM fts WHERE rowid IN (
               SELECT id FROM fts_metadata WHERE chunkId IN (
                 SELECT id FROM chunks
                 WHERE id NOT IN (SELECT chunkId FROM chunk_tags)
               ) OR chunkId NOT IN (SELECT id FROM chunks)
             )`,
					); err != nil {
						return err
					}
				}
				if _, err := execInCtx(ctx, db,
					`DELETE FROM fts_metadata WHERE chunkId IN (
             SELECT id FROM chunks
             WHERE id NOT IN (SELECT chunkId FROM chunk_tags)
           ) OR chunkId NOT IN (SELECT id FROM chunks)`,
				); err != nil {
					return err
				}
			}
			if _, err := execInCtx(ctx, db,
				`DELETE FROM chunks
         WHERE id NOT IN (SELECT chunkId FROM chunk_tags)`,
			); err != nil {
				return err
			}
			if _, err := execInCtx(ctx, db,
				`DELETE FROM chunk_tags
         WHERE chunkId NOT IN (SELECT id FROM chunks)`,
			); err != nil {
				return err
			}
		}
		if tables["code_snippets"] && tables["code_snippets_tags"] {
			if _, err := execInCtx(ctx, db,
				`DELETE FROM code_snippets
         WHERE id NOT IN (SELECT snippetId FROM code_snippets_tags)`,
			); err != nil {
				return err
			}
			if _, err := execInCtx(ctx, db,
				`DELETE FROM code_snippets_tags
         WHERE snippetId NOT IN (SELECT id FROM code_snippets)`,
			); err != nil {
				return err
			}
		}
		if tables["global_cache"] && tables["tag_catalog"] {
			if _, err := execInCtx(ctx, db,
				`DELETE FROM global_cache WHERE NOT EXISTS (
           SELECT 1 FROM tag_catalog
           WHERE tag_catalog.cacheKey = global_cache.cacheKey
             AND tag_catalog.dir = global_cache.dir
             AND tag_catalog.branch = global_cache.branch
             AND tag_catalog.artifactId = global_cache.artifactId
         )`,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return removedStaleTagPairs, err
}

func maybeVacuum(ctx context.Context, db *sql.DB, now int64, lastVacuumAt *int64) (bool, error) {
	var pageCount, freelist int64
	if err := queryRowInCtx(ctx, db, "PRAGMA page_count").Scan(&pageCount); err != nil {
		pageCount = 0
	}
	if err := queryRowInCtx(ctx, db, "PRAGMA freelist_count").Scan(&freelist); err != nil {
		freelist = 0
	}
	freelistRatio := 0.0
	if pageCount > 0 {
		freelistRatio = float64(freelist) / float64(pageCount)
	}
	vacuumOverdue := lastVacuumAt == nil || now-*lastVacuumAt >= INDEX_MAINTENANCE_INTERVAL_MS
	if !vacuumOverdue && freelistRatio < VACUUM_FREELIST_RATIO {
		return false, nil
	}
	if pageCount == 0 {
		return false, nil
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return false, err
	}
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		return false, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return false, err
	}
	return true, nil
}

// RunIndexMaintenance 执行一次索引目录治理。
func RunIndexMaintenance(ctx context.Context, options IndexMaintenanceOptions) (IndexMaintenanceReport, error) {
	now := options.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	maxBytes := ResolveIndexMaxBytes(nil)
	if options.MaxBytes != nil {
		maxBytes = *options.MaxBytes
	}
	ttlMs := ResolveIndexTtlMs(nil)
	if options.TtlMs != nil {
		ttlMs = *options.TtlMs
	}
	activeTableNames := map[string]bool{}
	for _, name := range options.ActiveTableNames {
		activeTableNames[name] = true
	}
	isProtected := func(table lanceTableInfo) bool {
		if activeTableNames[table.name] {
			return true
		}
		for _, prefix := range options.ProtectedTablePrefixes {
			if strings.HasPrefix(table.name, prefix) {
				return true
			}
		}
		return false
	}

	empty := IndexMaintenanceReport{RemovedTables: []string{}}
	if !pathExists(options.IndexDir) {
		return empty, nil
	}

	totalBytesBefore, _ := measureTree(options.IndexDir)
	tables := listLanceTables(options.IndexDir)
	removedTables := []string{}
	var removedBytes int64
	removeTable := func(table lanceTableInfo) {
		_ = os.RemoveAll(table.dirPath)
		removedTables = append(removedTables, table.name)
		removedBytes += table.sizeBytes
	}

	cutoffMs := now - ttlMs
	survivors := []lanceTableInfo{}
	for _, table := range tables {
		if !isProtected(table) && table.newestMtimeMs < cutoffMs {
			removeTable(table)
		} else {
			survivors = append(survivors, table)
		}
	}

	projectedTotal := totalBytesBefore - removedBytes
	if projectedTotal > maxBytes {
		candidates := []lanceTableInfo{}
		for _, table := range survivors {
			if !isProtected(table) {
				candidates = append(candidates, table)
			}
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			return candidates[i].newestMtimeMs < candidates[j].newestMtimeMs
		})
		for _, table := range candidates {
			if projectedTotal <= maxBytes {
				break
			}
			removeTable(table)
			projectedTotal -= table.sizeBytes
		}
	}

	removedStaleTagPairs := 0
	vacuumed := false
	if options.DB != nil {
		var err error
		removedStaleTagPairs, err = cleanSqlite(ctx, options.DB, cutoffMs, options.ActiveTags, len(removedTables) > 0)
		if err != nil {
			return IndexMaintenanceReport{}, err
		}
		vacuumed, err = maybeVacuum(ctx, options.DB, now, options.LastVacuumAt)
		if err != nil {
			return IndexMaintenanceReport{}, err
		}
	}

	totalBytesAfter, _ := measureTree(options.IndexDir)
	report := IndexMaintenanceReport{
		TotalBytesBefore:     totalBytesBefore,
		TotalBytesAfter:      totalBytesAfter,
		RemovedTables:        removedTables,
		RemovedStaleTagPairs: removedStaleTagPairs,
		Vacuumed:             vacuumed,
		OverCap:              totalBytesAfter > maxBytes,
	}
	if len(removedTables) > 0 || removedStaleTagPairs > 0 || vacuumed || report.OverCap {
		util.Logger.Debug("Index maintenance", report)
	}
	return report, nil
}

type maintenanceMarker struct {
	LastRunAt    int64  `json:"lastRunAt"`
	LastVacuumAt *int64 `json:"lastVacuumAt"`
}

func readMarker(indexDir string) *maintenanceMarker {
	raw, err := os.ReadFile(filepath.Join(indexDir, markerFilename))
	if err != nil {
		return nil
	}
	var parsed struct {
		LastRunAt    any `json:"lastRunAt"`
		LastVacuumAt any `json:"lastVacuumAt"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	lastRunAt, ok := parsed.LastRunAt.(float64)
	if !ok {
		return nil
	}
	marker := &maintenanceMarker{LastRunAt: int64(lastRunAt)}
	if vacuum, ok := parsed.LastVacuumAt.(float64); ok {
		v := int64(vacuum)
		marker.LastVacuumAt = &v
	}
	return marker
}

// MaybeRunIndexMaintenance 按每周标记判断是否执行治理；仅在到期时才调用 prepare。
func MaybeRunIndexMaintenance(
	ctx context.Context,
	indexDir string,
	prepare func(context.Context) (IndexMaintenanceOptions, error),
	now int64,
	intervalMs int64,
	force bool,
) (*IndexMaintenanceReport, error) {
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	if intervalMs == 0 {
		intervalMs = INDEX_MAINTENANCE_INTERVAL_MS
	}
	if !pathExists(indexDir) {
		return nil, nil
	}
	marker := readMarker(indexDir)
	if !force && marker != nil && now-marker.LastRunAt < intervalMs {
		return nil, nil
	}

	writeMarker := func(lastVacuumAt *int64) {
		payload := map[string]any{"lastRunAt": now, "lastVacuumAt": lastVacuumAt}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_ = os.WriteFile(filepath.Join(indexDir, markerFilename), encoded, 0o644)
	}

	options, err := prepare(ctx)
	if err != nil {
		var existing *int64
		if marker != nil {
			existing = marker.LastVacuumAt
		}
		writeMarker(existing)
		return nil, err
	}
	options.IndexDir = indexDir
	options.Now = now
	if options.LastVacuumAt == nil && marker != nil {
		options.LastVacuumAt = marker.LastVacuumAt
	}
	report, err := RunIndexMaintenance(ctx, options)
	if err != nil {
		var existing *int64
		if marker != nil {
			existing = marker.LastVacuumAt
		}
		writeMarker(existing)
		return nil, err
	}
	var lastVacuum *int64
	if report.Vacuumed {
		lastVacuum = &now
	} else if marker != nil {
		lastVacuum = marker.LastVacuumAt
	}
	writeMarker(lastVacuum)
	return &report, nil
}
