// 索引数据库：tag_catalog/global_cache 表管理、事务封装与增量刷新计算。
// 来源：core/indexing/refreshIndex.ts
package indexing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DatabaseConnection 是 *sql.DB 的别名，对应 TS 的 sqlite Database 类型。
type DatabaseConnection = *sql.DB

// ---------------------------------------------------------------------------
// 事务封装
// ---------------------------------------------------------------------------

// txKey 标记当前 context 已在一个针对某连接的事务中。
type txKey struct{}

type txState struct {
	db *sql.DB
	tx *sql.Tx
}

var transactionMutexes sync.Map // map[*sql.DB]*sync.Mutex

func mutexForDB(db *sql.DB) *sync.Mutex {
	if mu, ok := transactionMutexes.Load(db); ok {
		return mu.(*sync.Mutex)
	}
	mu := &sync.Mutex{}
	actual, _ := transactionMutexes.LoadOrStore(db, mu)
	return actual.(*sync.Mutex)
}

// RunInTransaction 把 fn 包进一个事务；同一 ctx 上嵌套调用会加入外层事务，
// 独立顶层调用通过每连接互斥锁排队，避免并发 BEGIN 冲突。
func RunInTransaction(ctx context.Context, db *sql.DB, fn func(ctx context.Context) error) error {
	if state, ok := ctx.Value(txKey{}).(*txState); ok && state.db == db {
		return fn(ctx)
	}
	mu := mutexForDB(db)
	mu.Lock()
	defer mu.Unlock()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	txCtx := context.WithValue(ctx, txKey{}, &txState{db: db, tx: tx})
	if err := fn(txCtx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func execInCtx(ctx context.Context, db *sql.DB, query string, args ...any) (sql.Result, error) {
	if state, ok := ctx.Value(txKey{}).(*txState); ok && state.db == db {
		return state.tx.ExecContext(ctx, query, args...)
	}
	return db.ExecContext(ctx, query, args...)
}

func queryInCtx(ctx context.Context, db *sql.DB, query string, args ...any) (*sql.Rows, error) {
	if state, ok := ctx.Value(txKey{}).(*txState); ok && state.db == db {
		return state.tx.QueryContext(ctx, query, args...)
	}
	return db.QueryContext(ctx, query, args...)
}

func queryRowInCtx(ctx context.Context, db *sql.DB, query string, args ...any) *sql.Row {
	if state, ok := ctx.Value(txKey{}).(*txState); ok && state.db == db {
		return state.tx.QueryRowContext(ctx, query, args...)
	}
	return db.QueryRowContext(ctx, query, args...)
}

// ---------------------------------------------------------------------------
// SqliteDb 单例连接
// ---------------------------------------------------------------------------

type sqliteDbHolder struct {
	mu         sync.Mutex
	db         *sql.DB
	sqlitePath string
}

// SqliteDb 管理索引 sqlite 全局连接（对应 TS 的 SqliteDb 类静态方法）。
var SqliteDb = &sqliteDbHolder{}

func createTables(ctx context.Context, db *sql.DB) error {
	statements := []string{
		"PRAGMA journal_mode=WAL;",
		`CREATE TABLE IF NOT EXISTS tag_catalog (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            dir STRING NOT NULL,
            branch STRING NOT NULL,
            artifactId STRING NOT NULL,
            path STRING NOT NULL,
            cacheKey STRING NOT NULL,
            lastUpdated INTEGER NOT NULL
        )`,
		`CREATE TABLE IF NOT EXISTS global_cache (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            cacheKey STRING NOT NULL,
            dir STRING NOT NULL,
            branch STRING NOT NULL,
            artifactId STRING NOT NULL
        )`,
		`CREATE TABLE IF NOT EXISTS indexing_lock (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            locked BOOLEAN NOT NULL,
            timestamp INTEGER NOT NULL,
            dirs STRING NOT NULL
        )`,
		`DELETE FROM tag_catalog
    WHERE id NOT IN (
      SELECT MIN(id)
      FROM tag_catalog
      GROUP BY dir, branch, artifactId, path, cacheKey
    )`,
		`DELETE FROM global_cache
    WHERE id NOT IN (
      SELECT MIN(id)
      FROM global_cache
      GROUP BY cacheKey, dir, branch, artifactId
    )`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_tag_catalog_unique
     ON tag_catalog(dir, branch, artifactId, path, cacheKey)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_global_cache_unique
     ON global_cache(cacheKey, dir, branch, artifactId)`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

// Get 返回共享连接；索引文件被删除或路径变化时重新打开。
func (s *sqliteDbHolder) Get(ctx context.Context) (*sql.DB, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		if s.sqlitePath == util.GetIndexSqlitePath() {
			if _, err := os.Stat(s.sqlitePath); err == nil {
				return s.db, nil
			}
		}
		// 路径变了或文件没了：先关旧句柄再重开，别把它的文件占用留在旧目录。
		_ = s.db.Close()
		s.db = nil
	}
	s.sqlitePath = util.GetIndexSqlitePath()
	if err := os.MkdirAll(dirOf(s.sqlitePath), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", s.sqlitePath)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 3000;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := createTables(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.db = db
	return db, nil
}

// Close 关闭缓存连接，便于测试删除临时目录。
func (s *sqliteDbHolder) Close() error {
	s.mu.Lock()
	db := s.db
	s.db = nil
	s.mu.Unlock()
	if db != nil {
		return db.Close()
	}
	return nil
}

func dirOf(path string) string {
	idx := strings.LastIndexAny(path, "/\\")
	if idx <= 0 {
		return "."
	}
	return path[:idx]
}

// ---------------------------------------------------------------------------
// 增量计算
// ---------------------------------------------------------------------------

type savedItem struct {
	path        string
	cacheKey    string
	lastUpdated int64
}

func getSavedItemsForTag(ctx context.Context, tag core.IndexTag) ([]savedItem, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := queryInCtx(ctx, db,
		`SELECT path, cacheKey, lastUpdated FROM tag_catalog
    WHERE dir = ? AND branch = ? AND artifactId = ?`,
		tag.Directory, tag.Branch, tag.ArtifactID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []savedItem{}
	for rows.Next() {
		var item savedItem
		if err := rows.Scan(&item.path, &item.cacheKey, &item.lastUpdated); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type addRemoveResultType string

const (
	addRemoveAdd               addRemoveResultType = "add"
	addRemoveRemove            addRemoveResultType = "remove"
	addRemoveUpdateNewVersion  addRemoveResultType = "updateNewVersion"
	addRemoveUpdateOldVersion  addRemoveResultType = "updateOldVersion"
	addRemoveUpdateLastUpdated addRemoveResultType = "updateLastUpdated"
	addRemoveCompute           addRemoveResultType = "compute"
)

// MAX_FILE_SIZE_BYTES 是单文件索引上限（5MB）。
const maxFileSizeBytes = 5 * 1024 * 1024

func getAddRemoveForTag(
	ctx context.Context,
	tag core.IndexTag,
	currentFiles core.FileStatsMap,
	readFile func(path string) (string, error),
) (add []PathAndCacheKey, remove []PathAndCacheKey, updateLastUpdated []PathAndCacheKey, markComplete MarkCompleteCallback, err error) {
	newLastUpdatedTimestamp := time.Now().UnixMilli()
	files := make(map[string]core.FileStats, len(currentFiles))
	for path, stats := range currentFiles {
		if stats.Size > maxFileSizeBytes {
			continue
		}
		files[path] = stats
	}

	saved, err := getSavedItemsForTag(ctx, tag)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	updateNewVersion := []PathAndCacheKey{}
	updateOldVersion := []PathAndCacheKey{}
	remove = []PathAndCacheKey{}
	updateLastUpdated = []PathAndCacheKey{}

	type pathGroup struct {
		latest      savedItem
		allVersions []string
	}
	pathGroups := map[string]*pathGroup{}
	groupOrder := []string{}
	for _, item := range saved {
		group, ok := pathGroups[item.path]
		if !ok {
			pathGroups[item.path] = &pathGroup{
				latest:      item,
				allVersions: []string{item.cacheKey},
			}
			groupOrder = append(groupOrder, item.path)
			continue
		}
		group.allVersions = append(group.allVersions, item.cacheKey)
		if item.lastUpdated > group.latest.lastUpdated {
			group.latest = item
		}
	}

	for _, path := range groupOrder {
		group := pathGroups[path]
		stats, exists := files[path]
		if !exists {
			for _, version := range group.allVersions {
				remove = append(remove, PathAndCacheKey{Path: path, CacheKey: version})
			}
			continue
		}
		if group.latest.lastUpdated < stats.LastModified {
			contents, readErr := readFile(path)
			if readErr != nil {
				// TS 中此处异常会向上冒泡，保持同样行为。
				return nil, nil, nil, nil, readErr
			}
			newHash := calculateHash(contents)
			if group.latest.cacheKey != newHash {
				updateNewVersion = append(updateNewVersion, PathAndCacheKey{Path: path, CacheKey: newHash})
				for _, version := range group.allVersions {
					updateOldVersion = append(updateOldVersion, PathAndCacheKey{Path: path, CacheKey: version})
				}
			} else {
				updateLastUpdated = append(updateLastUpdated, PathAndCacheKey{Path: path, CacheKey: group.latest.cacheKey})
				for _, version := range group.allVersions {
					if version != group.latest.cacheKey {
						updateOldVersion = append(updateOldVersion, PathAndCacheKey{Path: path, CacheKey: version})
					}
				}
			}
		}
		delete(files, path)
	}

	newPaths := make([]string, 0, len(files))
	for path := range files {
		newPaths = append(newPaths, path)
	}
	// 排序只为确定性；只影响新增文件的处理顺序，不影响结果集合。
	sort.Strings(newPaths)
	add = make([]PathAndCacheKey, 0, len(newPaths))
	for _, path := range newPaths {
		contents, readErr := readFile(path)
		if readErr != nil {
			return nil, nil, nil, nil, readErr
		}
		add = append(add, PathAndCacheKey{Path: path, CacheKey: calculateHash(contents)})
	}

	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	markComplete = func(ctx context.Context, items []PathAndCacheKey, resultType IndexResultType) error {
		actionType, mapErr := mapIndexResultTypeToAddRemoveResultType(resultType)
		if mapErr != nil {
			return mapErr
		}
		return RunInTransaction(ctx, db, func(ctx context.Context) error {
			for _, item := range items {
				switch actionType {
				case addRemoveCompute, addRemoveAdd:
					if _, err := execInCtx(ctx, db,
						"REPLACE INTO tag_catalog (path, cacheKey, lastUpdated, dir, branch, artifactId) VALUES (?, ?, ?, ?, ?, ?)",
						item.Path, item.CacheKey, newLastUpdatedTimestamp, tag.Directory, tag.Branch, tag.ArtifactID,
					); err != nil {
						return err
					}
				case addRemoveRemove:
					if _, err := execInCtx(ctx, db,
						`DELETE FROM tag_catalog WHERE
              cacheKey = ? AND
              path = ? AND
              dir = ? AND
              branch = ? AND
              artifactId = ?`,
						item.CacheKey, item.Path, tag.Directory, tag.Branch, tag.ArtifactID,
					); err != nil {
						return err
					}
				case addRemoveUpdateLastUpdated, addRemoveUpdateNewVersion:
					if _, err := execInCtx(ctx, db,
						`UPDATE tag_catalog SET
                cacheKey = ?,
                lastUpdated = ?
             WHERE
                path = ? AND
                dir = ? AND
                branch = ? AND
                artifactId = ?`,
						item.CacheKey, newLastUpdatedTimestamp, item.Path, tag.Directory, tag.Branch, tag.ArtifactID,
					); err != nil {
						return err
					}
				case addRemoveUpdateOldVersion:
					// 旧版本缓存记录无需更新标签目录。
				}
			}
			return nil
		})
	}

	return append(add, updateNewVersion...), append(remove, updateOldVersion...), updateLastUpdated, markComplete, nil
}

// getTagsFromGlobalCache 查询某 cacheKey 在全局缓存中已有的 (dir, branch, artifactId) 标签。
func getTagsFromGlobalCache(ctx context.Context, cacheKey string, artifactID string) ([]core.IndexTag, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := queryInCtx(ctx, db,
		"SELECT dir, branch, artifactId FROM global_cache WHERE cacheKey = ? AND artifactId = ?",
		cacheKey, artifactID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []core.IndexTag{}
	for rows.Next() {
		var tag core.IndexTag
		if err := rows.Scan(&tag.Directory, &tag.Branch, &tag.ArtifactID); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

func calculateHash(fileContents string) string {
	sum := sha256.Sum256([]byte(fileContents))
	return hex.EncodeToString(sum[:])
}

func mapIndexResultTypeToAddRemoveResultType(resultType IndexResultType) (addRemoveResultType, error) {
	switch resultType {
	case IndexResultTypeUpdateLastUpdated:
		return addRemoveUpdateLastUpdated, nil
	case IndexResultTypeCompute:
		return addRemoveCompute, nil
	case IndexResultTypeAddTag:
		return addRemoveAdd, nil
	case IndexResultTypeDelete, IndexResultTypeRemoveTag:
		return addRemoveRemove, nil
	default:
		return "", fmt.Errorf("Unexpected result type: %s", resultType)
	}
}

// GetComputeDeleteAddRemove 对比当前文件与标签目录，算出需要计算/删除/增删标签的条目，
// 并返回组合了全局缓存更新的标记完成回调。
func GetComputeDeleteAddRemove(
	ctx context.Context,
	tag core.IndexTag,
	currentFiles core.FileStatsMap,
	readFile func(path string) (string, error),
	repoName *string,
) (RefreshIndexResults, []PathAndCacheKey, MarkCompleteCallback, error) {
	add, remove, lastUpdated, markComplete, err := getAddRemoveForTag(ctx, tag, currentFiles, readFile)
	if err != nil {
		return RefreshIndexResults{}, nil, nil, err
	}

	compute := []PathAndCacheKey{}
	del := []PathAndCacheKey{}
	addTag := []PathAndCacheKey{}
	removeTag := []PathAndCacheKey{}

	for _, item := range add {
		existingTags, tagsErr := getTagsFromGlobalCache(ctx, item.CacheKey, tag.ArtifactID)
		if tagsErr != nil {
			return RefreshIndexResults{}, nil, nil, tagsErr
		}
		if len(existingTags) > 0 {
			addTag = append(addTag, item)
		} else {
			compute = append(compute, item)
		}
	}

	for _, item := range remove {
		existingTags, tagsErr := getTagsFromGlobalCache(ctx, item.CacheKey, tag.ArtifactID)
		if tagsErr != nil {
			return RefreshIndexResults{}, nil, nil, tagsErr
		}
		if len(existingTags) > 1 {
			removeTag = append(removeTag, item)
		} else {
			del = append(del, item)
		}
	}

	results := RefreshIndexResults{
		Compute:   compute,
		Del:       del,
		AddTag:    addTag,
		RemoveTag: removeTag,
	}

	globalCacheIndex, err := CreateGlobalCacheCodeBaseIndex(ctx)
	if err != nil {
		return RefreshIndexResults{}, nil, nil, err
	}

	combined := func(ctx context.Context, items []PathAndCacheKey, resultType IndexResultType) error {
		db, dbErr := SqliteDb.Get(ctx)
		if dbErr != nil {
			return dbErr
		}
		return RunInTransaction(ctx, db, func(ctx context.Context) error {
			if err := markComplete(ctx, items, resultType); err != nil {
				return err
			}
			// 只更新时间戳不改变共享缓存键；全局缓存索引不参与这一结果类型。
			if resultType == IndexResultTypeUpdateLastUpdated {
				return nil
			}
			scoped := RefreshIndexResults{}
			switch resultType {
			case IndexResultTypeCompute:
				scoped.Compute = items
			case IndexResultTypeDelete:
				scoped.Del = items
			case IndexResultTypeAddTag:
				scoped.AddTag = items
			case IndexResultTypeRemoveTag:
				scoped.RemoveTag = items
			default:
				return fmt.Errorf("Unexpected result type: %s", resultType)
			}
			for update := range globalCacheIndex.Update(ctx, tag, scoped, func(context.Context, []PathAndCacheKey, IndexResultType) error { return nil }, repoName) {
				if update.Status == "error" {
					return errors.New(update.Desc)
				}
			}
			return nil
		})
	}

	return results, lastUpdated, combined, nil
}

// ---------------------------------------------------------------------------
// GlobalCacheCodeBaseIndex
// ---------------------------------------------------------------------------

// GlobalCacheCodeBaseIndex 维护 global_cache 表以跟踪跨标签共享的缓存键。
type GlobalCacheCodeBaseIndex struct {
	db DatabaseConnection
}

// ArtifactID 返回索引器标识。
func (g *GlobalCacheCodeBaseIndex) ArtifactID() string { return "globalCache" }

// RelativeExpectedTime 返回相对耗时权重。
func (g *GlobalCacheCodeBaseIndex) RelativeExpectedTime() float64 { return 1 }

// CreateGlobalCacheCodeBaseIndex 创建使用全局 sqlite 连接的实例。
func CreateGlobalCacheCodeBaseIndex(ctx context.Context) (*GlobalCacheCodeBaseIndex, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	return &GlobalCacheCodeBaseIndex{db: db}, nil
}

// Update 在同一事务内删除 / 添加缓存键并产出完成事件。
func (g *GlobalCacheCodeBaseIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results RefreshIndexResults,
	_ MarkCompleteCallback,
	_ *string,
) <-chan core.IndexingProgressUpdate {
	ch := make(chan core.IndexingProgressUpdate, 1)
	db := g.db
	err := RunInTransaction(ctx, db, func(ctx context.Context) error {
		remove := append(append([]PathAndCacheKey{}, results.Del...), results.RemoveTag...)
		add := append(append([]PathAndCacheKey{}, results.Compute...), results.AddTag...)
		for _, item := range remove {
			if _, err := execInCtx(ctx, db,
				"DELETE FROM global_cache WHERE cacheKey = ? AND dir = ? AND branch = ? AND artifactId = ?",
				item.CacheKey, tag.Directory, tag.Branch, tag.ArtifactID,
			); err != nil {
				return err
			}
		}
		for _, item := range add {
			if _, err := execInCtx(ctx, db,
				"REPLACE INTO global_cache (cacheKey, dir, branch, artifactId) VALUES (?, ?, ?, ?)",
				item.CacheKey, tag.Directory, tag.Branch, tag.ArtifactID,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		ch <- core.IndexingProgressUpdate{Progress: 1, Desc: err.Error(), Status: "error"}
		close(ch)
		return ch
	}
	ch <- core.IndexingProgressUpdate{Progress: 1, Desc: "Done updating global cache", Status: "done"}
	close(ch)
	return ch
}

// ---------------------------------------------------------------------------
// SQLite LIKE 模式截断与索引锁
// ---------------------------------------------------------------------------

const sqliteMaxLikePatternLength = 50000

// TruncateToLastNBytes 保留字符串末尾不超过 maxBytes 字节的部分（不截断 UTF-8 字符）。
func TruncateToLastNBytes(input string, maxBytes int) string {
	bytes := 0
	startIndex := 0
	for i := len(input); i > 0; {
		r, size := utf8.DecodeLastRuneInString(input[:i])
		_ = r
		i -= size
		bytes += size
		if bytes > maxBytes {
			startIndex = i + size
			break
		}
	}
	return input[startIndex:]
}

// TruncateSqliteLikePattern 把 LIKE 模式截断到 SQLite 上限以内。
func TruncateSqliteLikePattern(input string, safety ...int) string {
	margin := 100
	if len(safety) > 0 {
		margin = safety[0]
	}
	return TruncateToLastNBytes(input, sqliteMaxLikePatternLength-margin)
}

// IndexLockRow 是索引锁表的一行。
type IndexLockRow struct {
	Locked    bool
	Dirs      string
	Timestamp int64
}

// IndexLock 管理 indexing_lock 表。
type IndexLock struct{}

func indexLockTableName() string { return "indexing_lock" }

// IsLocked 读取当前锁记录；无锁返回 nil。
func (IndexLock) IsLocked(ctx context.Context) (*IndexLockRow, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	row := queryRowInCtx(ctx, db,
		"SELECT locked, dirs, timestamp FROM "+indexLockTableName()+" WHERE locked = ?", true,
	)
	var result IndexLockRow
	if err := row.Scan(&result.Locked, &result.Dirs, &result.Timestamp); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &result, nil
}

// Lock 写入锁记录。
func (IndexLock) Lock(ctx context.Context, dirs string) error {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return err
	}
	_, err = execInCtx(ctx, db,
		"INSERT INTO "+indexLockTableName()+" (locked, timestamp, dirs) VALUES (?, ?, ?)",
		true, time.Now().UnixMilli(), dirs,
	)
	return err
}

// UpdateTimestamp 刷新锁时间戳。
func (IndexLock) UpdateTimestamp(ctx context.Context) error {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return err
	}
	_, err = execInCtx(ctx, db,
		"UPDATE "+indexLockTableName()+" SET timestamp = ? where locked = ?",
		time.Now().UnixMilli(), true,
	)
	return err
}

// Unlock 删除锁记录。
func (IndexLock) Unlock(ctx context.Context) error {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return err
	}
	_, err = execInCtx(ctx, db, "DELETE FROM "+indexLockTableName()+" WHERE locked = ?", true)
	return err
}

func runIndexUpdate(ctx context.Context, fn func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error) <-chan core.IndexingProgressUpdate {
	return RunUpdate(ctx, fn)
}

func placeholdersFor(n int) string { return PlaceholdersFor(n) }
