// 文件用途：工具结果的统一错误格式、内联上限、大输出落盘与排序等公共 helper。
//
// 来源：core/tools/toolOutput.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FormatToolErrorOptions 是 formatToolError 的入参。
type FormatToolErrorOptions struct {
	What     string
	Why      string
	NextStep string
}

// FormatToolError 生成工具失败时统一的三段式文案：what / why / next step。
// 失败信息点明失败之处、原因与下一步，模型才能自我修正而不是重复同一调用。
func FormatToolError(options FormatToolErrorOptions) string {
	lines := []string{"Error: " + options.What}
	if options.Why != "" {
		lines = append(lines, "Why: "+options.Why)
	}
	if options.NextStep != "" {
		lines = append(lines, "Next step: "+options.NextStep)
	}
	return strings.Join(lines, "\n")
}

// DEFAULT_INLINE_MAX_CHARS 是会话内联携带工具结果字符上限的默认值。
// 与流层 cap（同为 TNT_MAX_TOOL_RESULT_CHARS）一致：超过后该层只保留 2000 字符头预览
// 与落盘路径，会切掉命令答案所在的尾部与续读提示，因此工具层自己把内联结果控制在此预算内。
const DEFAULT_INLINE_MAX_CHARS = 25_000

// InlineToolResultMaxChars 返回当前会话内联工具结果字符上限。
func InlineToolResultMaxChars() int {
	return util.ParseEnvNumber(os.Getenv("TNT_MAX_TOOL_RESULT_CHARS"), DEFAULT_INLINE_MAX_CHARS)
}

// MAX_SPILLED_FILES 是落盘目录最多保留的最新文件数；目录没有其他清理者。
const MAX_SPILLED_FILES = 50

// SPILL_PRUNE_MIN_AGE_MS 是落盘保护窗口：刚告知模型的落盘文件必须还能读回，
// 仅按数量清理会在突发写入时删掉刚引用的文件，因此窗口内只做软上限。
const SPILL_PRUNE_MIN_AGE_MS = int64(60 * 60 * 1000)

// spillFileRE 只匹配本模块写出的文件：`<tool>-<ISO stamp>-<suffix>.txt`。
// 目录里其它文件（用户文件、子目录、符号链接）无论多旧都不能删，也不计入上限。
var spillFileRE = regexp.MustCompile(`^.+-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-\d{3}Z-[0-9a-z]{6}\.txt$`)

// storageToolOutputDir 返回全局目录下的工具输出落盘目录（等价 core/storage/layout.ts）。
// shortcut: core/storage/layout.ts（batch 14）尚未落盘；路径固定为 <globalDir>/cache/tool-output，
// 落盘后改为调用其 StorageToolOutputDir。
func storageToolOutputDir(globalDir string) string {
	return filepath.Join(globalDir, "cache", "tool-output")
}

// currentSessionToolResultCache 是 toolResultCache 的会话索引注入点。
// shortcut: core/session/index.ts（batch 14）未落盘前不自动索引落盘文件；落盘后接入。
var storeSpilledToolOutput func(toolName, content, filePath string)

type spillCandidate struct {
	file    string
	full    string
	mtimeMs int64
}

func pruneOldest(dir, protectPath string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	now := time.Now().UnixMilli()
	candidates := make([]spillCandidate, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !spillFileRE.MatchString(name) {
			continue
		}
		full := filepath.Join(dir, name)
		info, statErr := os.Lstat(full)
		if statErr != nil || !info.Mode().IsRegular() {
			// 读目录与 stat 之间文件消失：没有可清理的东西。
			continue
		}
		candidates = append(candidates, spillCandidate{file: name, full: full, mtimeMs: info.ModTime().UnixMilli()})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].mtimeMs > candidates[j].mtimeMs
	})
	if len(candidates) <= MAX_SPILLED_FILES {
		return
	}
	for _, candidate := range candidates[MAX_SPILLED_FILES:] {
		if candidate.full == protectPath || now-candidate.mtimeMs < SPILL_PRUNE_MIN_AGE_MS {
			continue
		}
		_ = os.Remove(candidate.full)
	}
}

var spillSafeToolRE = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// SpillToolOutput 把工具完整输出写到全局目录 `cache/tool-output/` 并返回路径，
// 写入失败返回 nil。截断而无落盘会丢失信息，模型只能重跑工具恢复；
// 有落盘则会话携带摘要与路径，其余内容仍可通过 Read/Search 读取该文件。
func SpillToolOutput(toolName, content string) *string {
	dir := storageToolOutputDir(util.GlobalDir(""))
	// 工具输出可能包含命令打印的任何内容（含环境变量里的密钥），目录与文件设为仅属主可读写。
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	_ = os.Chmod(dir, 0o700)

	safeTool := spillSafeToolRE.ReplaceAllString(toolName, "_")
	if safeTool == "" {
		safeTool = "tool"
	}
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	suffix := randomSpillSuffix()
	candidate := filepath.Join(dir, fmt.Sprintf("%s-%s-%s.txt", safeTool, stamp, suffix))
	safeContent := util.RedactToolResultForModel(content, toolName)
	if err := os.WriteFile(candidate, []byte(safeContent), 0o600); err != nil {
		return nil
	}
	pruneOldest(dir, candidate)
	// 会话内的落盘同时进入会话工具结果缓存索引，参与空闲/上限淘汰并支持后续按路径解释恢复方式。
	if storeSpilledToolOutput != nil {
		storeSpilledToolOutput(toolName, safeContent, candidate)
	}
	return &candidate
}

// randomSpillSuffix 生成 6 位 base36 后缀（SPILL_FILE_RE 要求 6 字符）。
func randomSpillSuffix() string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, 6)
	seed := time.Now().UnixNano()
	for i := range out {
		seed = seed*6364136223846793005 + 1442695040888963407
		out[i] = alphabet[uint64(seed>>33)%uint64(len(alphabet))]
	}
	return string(out)
}

// SpillNoteOptions 是 spillNote 的入参。
type SpillNoteOptions struct {
	ToolName           string
	FullContent        string
	OmittedDescription string
}

// SpillNote 生成截断结果末尾的说明句：省略了多少、完整内容在哪。
// 没有路径模型无法区分被截断的答案和完整答案，没有数量无法判断缺失部分是否重要。
func SpillNote(options SpillNoteOptions) string {
	spillPath := SpillToolOutput(options.ToolName, options.FullContent)
	total := formatLocaleNumber(int64(len([]rune(options.FullContent))))
	if spillPath != nil {
		return fmt.Sprintf("[Output truncated: %s. Full output (%s characters) saved to %s - Read or Search that file for the part you need.]",
			options.OmittedDescription, total, *spillPath)
	}
	return fmt.Sprintf("[Output truncated: %s. The full output (%s characters) could not be saved to a file, so re-run with a narrower request if you need the rest.]",
		options.OmittedDescription, total)
}

var searchPathSegmentSplitRE = regexp.MustCompile(`[\\/]+`)

// DefaultSearchExcludes 返回搜索/列目录默认下钻时需要排除的目录。
// ripgrep 会遵循 .gitignore，但无 .gitignore 的树（或未列 node_modules）会返回依赖匹配淹没项目匹配，
// .git 内部也永远不是源码；调用方显式在路径或模式里点名时让出默认排除。
func DefaultSearchExcludes(searchPath string, filePattern string) []string {
	segments := searchPathSegmentSplitRE.Split(searchPath, -1)
	hasSegment := func(name string) bool {
		for _, segment := range segments {
			if segment == name {
				return true
			}
		}
		return false
	}
	var excludes []string
	if !hasSegment("node_modules") && !strings.Contains(filePattern, "node_modules") {
		excludes = append(excludes, "**/node_modules/**")
	}
	if !hasSegment(".git") {
		excludes = append(excludes, "**/.git/**")
	}
	return excludes
}

var searchLineKeyRE = regexp.MustCompile(`^(.*?):(\d+):`)

// SortSearchLines 按路径、行号、整行排序，使同一搜索每次返回同样的文本，
// 提示缓存与模型的对比都依赖这一稳定性。
func SortSearchLines(lines []string) []string {
	type keyed struct {
		path string
		line int
		raw  string
	}
	items := make([]keyed, len(lines))
	for i, line := range lines {
		items[i] = keyed{path: line, raw: line}
		if match := searchLineKeyRE.FindStringSubmatch(line); match != nil {
			lineNo, _ := strconv.Atoi(match[2])
			items[i] = keyed{path: match[1], line: lineNo, raw: line}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].path != items[j].path {
			return items[i].path < items[j].path
		}
		if items[i].line != items[j].line {
			return items[i].line < items[j].line
		}
		return items[i].raw < items[j].raw
	})
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.raw
	}
	return out
}
