// 代码片段索引：用 tree-sitter 提取声明/引用片段，存入 sqlite 并支持按标签检索。
//
// 来源：core/indexing/CodeSnippetsIndex.ts
package indexing

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SnippetChunk 是带标题与签名的代码片段。
type SnippetChunk struct {
	core.ChunkWithoutID
	Title     string
	Signature string
}

// CodeSnippetsCodebaseIndex 是代码片段索引器。
type CodeSnippetsCodebaseIndex struct {
	ide core.IDE
}

// NewCodeSnippetsCodebaseIndex 创建代码片段索引器。
func NewCodeSnippetsCodebaseIndex(ide core.IDE) *CodeSnippetsCodebaseIndex {
	return &CodeSnippetsCodebaseIndex{ide: ide}
}

// ArtifactID 返回索引器标识。
func (c *CodeSnippetsCodebaseIndex) ArtifactID() string { return "codeSnippets" }

// RelativeExpectedTime 返回相对耗时权重。
func (c *CodeSnippetsCodebaseIndex) RelativeExpectedTime() float64 { return 1 }

func createCodeSnippetTables(ctx context.Context, db *sql.DB) error {
	if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS code_snippets (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL,
        cacheKey TEXT NOT NULL,
        content TEXT NOT NULL,
        title TEXT NOT NULL,
        signature TEXT,
        startLine INTEGER NOT NULL,
        endLine INTEGER NOT NULL
    )`); err != nil {
		return err
	}
	if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS code_snippets_tags (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      tag TEXT NOT NULL,
      snippetId INTEGER NOT NULL,
      FOREIGN KEY (snippetId) REFERENCES code_snippets (id)
    )`); err != nil {
		return err
	}

	if err := util.Migrate("add_signature_column", func() error {
		rows, err := queryInCtx(ctx, db, "PRAGMA table_info(code_snippets)")
		if err != nil {
			return err
		}
		defer rows.Close()
		hasSignature := false
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				return err
			}
			if name == "signature" {
				hasSignature = true
			}
		}
		if !hasSignature {
			_, err = execInCtx(ctx, db, `ALTER TABLE code_snippets ADD COLUMN signature TEXT;`)
		}
		return err
	}, nil); err != nil {
		return err
	}

	return util.Migrate("delete_duplicate_code_snippets", func() error {
		statements := []string{
			`DELETE FROM code_snippets
        WHERE id NOT IN (
          SELECT MIN(id)
          FROM code_snippets
          GROUP BY path, cacheKey, content, title, startLine, endLine
        )`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_code_snippets_unique
        ON code_snippets (path, cacheKey, content, title, startLine, endLine)`,
			`DELETE FROM code_snippets
        WHERE id IN (
          SELECT snippetId
          FROM code_snippets_tags
          WHERE (snippetId, tag) IN (
            SELECT snippetId, tag
            FROM code_snippets_tags
            GROUP BY snippetId, tag
            HAVING COUNT(*) > 1
          )
        )`,
			`DELETE FROM code_snippets_tags
        WHERE id NOT IN (
          SELECT MIN(id)
          FROM code_snippets_tags
          GROUP BY snippetId, tag
        )`,
			`CREATE UNIQUE INDEX IF NOT EXISTS idx_snippetId_tag
        ON code_snippets_tags (snippetId, tag)`,
		}
		for _, stmt := range statements {
			if _, err := execInCtx(ctx, db, stmt); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// snippetFromMatch 把一次查询命中整理成标题、签名和正文。
func snippetFromMatch(match util.QueryMatch) SnippetChunk {
	bodyTypesToTreatAsSignatures := map[string]struct{}{
		"interface_declaration": {},
		"struct_item":           {},
		"type_spec":             {},
	}
	bodyCaptureGroupPrefixes := map[string]struct{}{
		"definition": {},
		"reference":  {},
	}
	title := ""
	content := ""
	signature := ""
	startLine := 0
	endLine := 0
	hasSeenBody := false
	for _, capture := range match.Captures {
		trimmedCaptureName := strings.Split(capture.Name, ".")[0]
		if _, isBody := bodyCaptureGroupPrefixes[trimmedCaptureName]; isBody {
			if _, signatureType := bodyTypesToTreatAsSignatures[capture.Type]; signatureType {
				signature = capture.Text
				hasSeenBody = true
			}
			content = capture.Text
			startLine = capture.StartPosition.Row
			endLine = capture.EndPosition.Row
		} else {
			if trimmedCaptureName == "name" {
				title = capture.Text
			}
			if !hasSeenBody {
				signature += capture.Text + " "
				if trimmedCaptureName == "comment" {
					signature += "\n"
				}
			}
		}
	}
	return SnippetChunk{
		ChunkWithoutID: core.ChunkWithoutID{
			Content:   content,
			StartLine: startLine,
			EndLine:   endLine,
		},
		Title:     title,
		Signature: signature,
	}
}

// GetSnippetsInFile 用语法查询提取文件中的代码片段。
func (c *CodeSnippetsCodebaseIndex) GetSnippetsInFile(ctx context.Context, filepath, contents string) ([]SnippetChunk, error) {
	parser, err := util.GetParserForFile(filepath)
	if err != nil {
		return nil, err
	}
	if parser == nil {
		return []SnippetChunk{}, nil
	}
	tree, err := parser.Parse(contents)
	if err != nil {
		return nil, err
	}
	if tree == nil {
		return []SnippetChunk{}, nil
	}
	defer tree.Delete()
	language := util.GetFullLanguageName(filepath)
	if language == "" {
		return []SnippetChunk{}, nil
	}
	query, ok := util.GetQueryForFile(filepath, fmt.Sprintf("code-snippet-queries/%s.scm", string(language)))
	if !ok || query == nil {
		return []SnippetChunk{}, nil
	}
	defer query.Delete()
	matches := query.Matches(tree)
	snippets := make([]SnippetChunk, 0, len(matches))
	for _, match := range matches {
		snippets = append(snippets, snippetFromMatch(match))
	}
	return snippets, nil
}

func (c *CodeSnippetsCodebaseIndex) computeAndStoreSnippets(ctx context.Context, db *sql.DB, tagString string, item PathAndCacheKey, markComplete MarkCompleteCallback, resultType IndexResultType) error {
	var snippets []SnippetChunk
	contents, err := c.ide.ReadFile(ctx, item.Path)
	if err == nil {
		if snippets, err = c.GetSnippetsInFile(ctx, item.Path, contents); err != nil {
			// 解析失败视为格式错误的代码，按 TS 语义忽略。
			snippets = nil
		}
	}
	return RunInTransaction(ctx, db, func(ctx context.Context) error {
		for _, snippet := range snippets {
			res, err := execInCtx(ctx, db,
				"REPLACE INTO code_snippets (path, cacheKey, content, title, signature, startLine, endLine) VALUES (?, ?, ?, ?, ?, ?, ?)",
				item.Path, item.CacheKey, snippet.Content, snippet.Title, snippet.Signature, snippet.StartLine, snippet.EndLine,
			)
			if err != nil {
				return err
			}
			lastID, _ := res.LastInsertId()
			if _, err := execInCtx(ctx, db, "REPLACE INTO code_snippets_tags (snippetId, tag) VALUES (?, ?)", lastID, tagString); err != nil {
				return err
			}
		}
		return markComplete(ctx, []PathAndCacheKey{item}, resultType)
	})
}

// Update 按标签执行代码片段索引更新。
func (c *CodeSnippetsCodebaseIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results RefreshIndexResults,
	markComplete MarkCompleteCallback,
	repoName *string,
) <-chan core.IndexingProgressUpdate {
	return runIndexUpdate(ctx, func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error {
		db, err := SqliteDb.Get(ctx)
		if err != nil {
			return err
		}
		if err := createCodeSnippetTables(ctx, db); err != nil {
			return err
		}
		tagString := TagToString(tag)

		for i, compute := range results.Compute {
			if err := c.computeAndStoreSnippets(ctx, db, tagString, compute, markComplete, IndexResultTypeCompute); err != nil {
				return err
			}
			emit(core.IndexingProgressUpdate{
				Desc:     "Indexing " + util.GetURIPathBasename(compute.Path),
				Progress: float64(i) / float64(len(results.Compute)),
				Status:   "indexing",
			})
		}

		for _, del := range results.Del {
			err := RunInTransaction(ctx, db, func(ctx context.Context) error {
				ids, err := selectIntIDs(ctx, db, "SELECT id FROM code_snippets WHERE path = ? AND cacheKey = ?", del.Path, del.CacheKey)
				if err != nil {
					return err
				}
				if len(ids) > 0 {
					placeholders := placeholdersFor(len(ids))
					args := anySlice(ids)
					if _, err := execInCtx(ctx, db, "DELETE FROM code_snippets_tags WHERE snippetId IN ("+placeholders+")", args...); err != nil {
						return err
					}
					if _, err := execInCtx(ctx, db, "DELETE FROM code_snippets WHERE id IN ("+placeholders+")", args...); err != nil {
						return err
					}
				}
				return markComplete(ctx, []PathAndCacheKey{del}, IndexResultTypeDelete)
			})
			if err != nil {
				return err
			}
		}

		for _, addTag := range results.AddTag {
			if err := c.computeAndStoreSnippets(ctx, db, tagString, addTag, markComplete, IndexResultTypeAddTag); err != nil {
				return err
			}
		}

		for _, removeTag := range results.RemoveTag {
			err := RunInTransaction(ctx, db, func(ctx context.Context) error {
				ids, err := selectIntIDs(ctx, db, "SELECT id FROM code_snippets WHERE cacheKey = ? AND path = ?", removeTag.CacheKey, removeTag.Path)
				if err != nil {
					return err
				}
				if len(ids) > 0 {
					placeholders := placeholdersFor(len(ids))
					args := append([]any{tagString}, anySlice(ids)...)
					if _, err := execInCtx(ctx, db, "DELETE FROM code_snippets_tags WHERE tag = ? AND snippetId IN ("+placeholders+")", args...); err != nil {
						return err
					}
				}
				return markComplete(ctx, []PathAndCacheKey{removeTag}, IndexResultTypeRemoveTag)
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// GetForID 按片段 id 读取上下文条目。
func (c *CodeSnippetsCodebaseIndex) GetForID(ctx context.Context, id int, workspaceDirs []string) (core.ContextItem, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return core.ContextItem{}, err
	}
	row := queryRowInCtx(ctx, db, "SELECT title, path, content FROM code_snippets WHERE id = ?", id)
	var title, path, content string
	if err := row.Scan(&title, &path, &content); err != nil {
		return core.ContextItem{}, err
	}
	last2Parts := util.GetLastNURIRelativePathParts(workspaceDirs, path, 2)
	uriResult, _ := util.FindURIInDirs(path, workspaceDirs)
	return core.ContextItem{
		Name:        title,
		Description: last2Parts,
		Content:     fmt.Sprintf("```%s\n%s\n```", uriResult.RelativePathOrBasename, content),
		URI:         &core.ContextItemUri{Type: "file", Value: path},
	}, nil
}

// GetAll 列出某标签下的全部片段子菜单项。
func (c *CodeSnippetsCodebaseIndex) GetAll(ctx context.Context, tag core.IndexTag) []core.ContextSubmenuItem {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return []core.ContextSubmenuItem{}
	}
	if err := createCodeSnippetTables(ctx, db); err != nil {
		return []core.ContextSubmenuItem{}
	}
	rows, err := queryInCtx(ctx, db, `SELECT cs.id, cs.path, cs.title
        FROM code_snippets cs
        JOIN code_snippets_tags cst ON cs.id = cst.snippetId
        WHERE cst.tag = ?;`, TagToString(tag))
	if err != nil {
		return []core.ContextSubmenuItem{}
	}
	defer rows.Close()
	items := []core.ContextSubmenuItem{}
	for rows.Next() {
		var id int
		var path, title string
		if err := rows.Scan(&id, &path, &title); err != nil {
			continue
		}
		items = append(items, core.ContextSubmenuItem{
			Title:       title,
			Description: util.GetLastNPathParts(path, 2),
			ID:          fmt.Sprintf("%d", id),
		})
	}
	return items
}

// PathsAndSignaturesResult 是 GetPathsAndSignatures 的返回值。
type PathsAndSignaturesResult struct {
	GroupedByURI    map[string][]string
	HasMoreSnippets bool
	HasMoreURIs     bool
}

// GetPathsAndSignatures 按 URI 分页读取路径与签名。
func (c *CodeSnippetsCodebaseIndex) GetPathsAndSignatures(
	ctx context.Context,
	workspaceDirs []string,
	uriOffset, uriBatchSize, snippetOffset, snippetBatchSize int,
) (PathsAndSignaturesResult, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return PathsAndSignaturesResult{}, err
	}
	if err := createCodeSnippetTables(ctx, db); err != nil {
		return PathsAndSignaturesResult{}, err
	}
	endIndex := uriOffset + uriBatchSize
	if endIndex > len(workspaceDirs) {
		endIndex = len(workspaceDirs)
	}
	uriBatch := workspaceDirs[uriOffset:endIndex]
	likePatterns := make([]string, len(uriBatch))
	for i, dir := range uriBatch {
		likePatterns[i] = dir + "%"
	}
	args := make([]any, 0, len(likePatterns)+2)
	for _, p := range likePatterns {
		args = append(args, p)
	}
	args = append(args, snippetBatchSize, snippetOffset)

	// TS 用 `? OR path LIKE ?` 拼接出 WHERE path LIKE ? OR path LIKE ? ... 的形式。
	query := fmt.Sprintf(`SELECT DISTINCT path, signature
    FROM code_snippets
    WHERE path LIKE %s
    ORDER BY path, signature
    LIMIT ? OFFSET ?`, strings.Join(makeRepeatWithSeparator(len(likePatterns), "?", " OR path LIKE "), ""))
	rows, err := queryInCtx(ctx, db, query, args...)
	if err != nil {
		return PathsAndSignaturesResult{}, err
	}
	defer rows.Close()

	grouped := map[string][]string{}
	rowCount := 0
	for rows.Next() {
		var path string
		var signature sql.NullString
		if err := rows.Scan(&path, &signature); err != nil {
			return PathsAndSignaturesResult{}, err
		}
		rowCount++
		grouped[path] = append(grouped[path], signature.String)
	}
	return PathsAndSignaturesResult{
		GroupedByURI:    grouped,
		HasMoreURIs:     endIndex < len(workspaceDirs),
		HasMoreSnippets: rowCount == snippetBatchSize,
	}, nil
}
