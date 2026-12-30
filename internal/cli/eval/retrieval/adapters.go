// 把各工具的答案转成排序后的命中，并把标注的 marker 解析到它所在的行。
//
// CodebaseSearch 从检索层自己的排序列表打分：外层工具只做格式化和截断，排序这里打的就是
// 模型看到的顺序。Search 与 Glob 则从工具输出打分，因为这两个工具的答案本身就是格式结果。
//
// 来源：extensions/cli/eval/retrieval/adapters.ts
package retrieval

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// CorpusFiles 返回语料根目录下的所有文件，路径相对根、用正斜杠，已排序。
func CorpusFiles(root string) []string {
	found := []string{}
	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			full := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				walk(full)
				continue
			}
			if rel, err := filepath.Rel(root, full); err == nil {
				found = append(found, filepath.ToSlash(rel))
			}
		}
	}
	walk(root)
	sort.Strings(found)
	return found
}

// LabelProblem 是一条不再能解析到唯一行的标注。
type LabelProblem struct {
	File   string
	Marker string
	Why    string
}

var searchLinePattern = regexp.MustCompile(`^(.*?):(\d+):`)
var splitLinesPattern = regexp.MustCompile(`\r?\n`)

// ResolveExpectations 解析每条查询的标注到行号。
//
// 标注只有在 marker 恰好出现在它指向文件的一行时才有价值：夹具改动挪走、复制或删掉这段
// 文字会在这里报告，而不是拿去对着找不到的行打分。
func ResolveExpectations(root string, queries []EvalQuery) (map[string][]ResolvedExpectation, []LabelProblem) {
	lineCache := map[string][]string{}
	read := func(file string) []string {
		if lines, ok := lineCache[file]; ok {
			return lines
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		var lines []string
		if err == nil {
			lines = splitLinesPattern.Split(string(data), -1)
		}
		lineCache[file] = lines
		return lines
	}

	resolved := map[string][]ResolvedExpectation{}
	problems := []LabelProblem{}

	for _, query := range queries {
		list := []ResolvedExpectation{}
		for _, expectation := range query.Expect {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(expectation.File))); err != nil {
				problems = append(problems, LabelProblem{
					File:   expectation.File,
					Marker: expectation.Marker,
					Why:    fmt.Sprintf("query %s labels a file the corpus does not contain", query.ID),
				})
				continue
			}
			hits := []int{}
			for index, line := range read(expectation.File) {
				if strings.Contains(line, expectation.Marker) {
					hits = append(hits, index+1)
				}
			}
			if len(hits) != 1 {
				problems = append(problems, LabelProblem{
					File:   expectation.File,
					Marker: expectation.Marker,
					Why: fmt.Sprintf("%s: %q matched %d lines in %s, expected exactly 1",
						query.ID, expectation.Marker, len(hits), expectation.File),
				})
				continue
			}
			list = append(list, ResolvedExpectation{Expectation: expectation, Line: hits[0]})
		}
		resolved[query.ID] = list
	}

	return resolved, problems
}

// RetrievalHitInput 是检索层返回的块，路径为工具看到的绝对路径。
type RetrievalHitInput struct {
	Filepath  string
	StartLine int
	EndLine   int
}

// FromRetrievalHits 把检索层的块转成相对语料的命中。
func FromRetrievalHits(root string, hits []RetrievalHitInput) ([]RankedHit, error) {
	ranked := make([]RankedHit, 0, len(hits))
	for _, hit := range hits {
		file, err := relativeToCorpus(root, hit.Filepath)
		if err != nil {
			return nil, err
		}
		start := hit.StartLine
		end := hit.EndLine
		ranked = append(ranked, RankedHit{File: file, StartLine: &start, EndLine: &end})
	}
	return ranked, nil
}

// FromSearchOutput 解析 `Search` 的 `<path>:<line>:<text>` 行。
func FromSearchOutput(root, output string) ([]RankedHit, error) {
	hits := []RankedHit{}
	for _, line := range strings.Split(output, "\n") {
		match := searchLinePattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		startLine := atoiSafe(match[2])
		file, err := relativeToCorpus(root, match[1])
		if err != nil {
			return nil, err
		}
		start := startLine
		end := startLine
		hits = append(hits, RankedHit{File: file, StartLine: &start, EndLine: &end})
	}
	return hits, nil
}

// FromGlobOutput 解析 `Glob` 输出的裸路径；末尾被截断时的说明行以 "(" 开头。
func FromGlobOutput(root, output string) ([]RankedHit, error) {
	hits := []RankedHit{}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "(") {
			continue
		}
		file, err := relativeToCorpus(root, line)
		if err != nil {
			return nil, err
		}
		hits = append(hits, RankedHit{File: file})
	}
	return hits, nil
}

type corpusIdentities struct {
	byPath map[string]string
	folded map[string]string
	names  []string
}

var identitiesByRoot = map[string]*corpusIdentities{}

func identities(root string) *corpusIdentities {
	if cached, ok := identitiesByRoot[root]; ok {
		return cached
	}
	byPath := map[string]string{}
	folded := map[string]string{}
	names := CorpusFiles(root)
	for _, rel := range names {
		given := filepath.Join(root, filepath.FromSlash(rel))
		byPath[given] = rel
		folded[strings.ToLower(given)] = rel
		if resolved, err := filepath.EvalSymlinks(given); err == nil {
			if abs, err := filepath.Abs(resolved); err == nil {
				resolved = abs
			}
			byPath[resolved] = rel
			folded[strings.ToLower(resolved)] = rel
		}
	}
	created := &corpusIdentities{byPath: byPath, folded: folded, names: names}
	identitiesByRoot[root] = created
	return created
}

func canonicalPath(file string) string {
	if resolved, err := filepath.EvalSymlinks(file); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	if abs, err := filepath.Abs(file); err == nil {
		return abs
	}
	return file
}

// fileURLToPath 处理索引把路径交回成 file:// URI 的情形。
func fileURLToPath(target string) string {
	plain := strings.TrimPrefix(target, "file://")
	if len(plain) > 2 && plain[0] == '/' && plain[2] == ':' {
		plain = plain[1:]
	}
	return plain
}

// relativeToCorpus 按文件身份（而不是字符串前缀）把返回的路径映射成语料相对路径。
//
// 索引汇报的工作区是操作系统规范化的拼写，而运行时创建它的路径可能是链接（macOS 的 /var →
// /private/var）或 8.3 短名（Windows）：两者相减会走到语料外面，读起来就成了“工具什么也没找到”。
func relativeToCorpus(root, target string) (string, error) {
	plain := target
	if strings.HasPrefix(target, "file:") {
		plain = fileURLToPath(target)
	}
	absolute := plain
	if !filepath.IsAbs(plain) {
		absolute = filepath.Join(root, plain)
	}

	indexed := identities(root)
	resolved := canonicalPath(absolute)
	known, ok := indexed.byPath[resolved]
	if !ok {
		known, ok = indexed.folded[strings.ToLower(resolved)]
	}
	if ok {
		return known, nil
	}

	// 两种拼写唯一保证一致的是运行时创建的语料目录名及其后缀。
	tail := "/" + filepath.Base(root) + "/"
	normalized := strings.ToLower(filepath.ToSlash(absolute))
	for _, rel := range indexed.names {
		if strings.HasSuffix(normalized, tail+strings.ToLower(filepath.ToSlash(rel))) {
			return rel, nil
		}
	}

	// 一个叫不出名字的答案不是漏掉的查询，而是坏掉的映射器：0.000 的地板会被读成检索退化。
	wasURI := "no"
	if strings.HasPrefix(target, "file:") {
		wasURI = "yes"
	}
	return "", fmt.Errorf(
		"Retrieval answered a path the corpus cannot name: %s\n"+
			"  root as created: %s\n"+
			"  root resolved:   %s\n"+
			"  answer resolved: %s\n"+
			"  was a file URI:  %s\n"+
			"  expected tail:   %s<label> over %d files",
		target, root, canonicalPath(root), resolved, wasURI, tail, len(indexed.names))
}

func atoiSafe(text string) int {
	value := 0
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			break
		}
		value = value*10 + int(ch-'0')
	}
	return value
}

// Runner 是评测替身：按工具名与查询取回排序命中。
type Runner func(tool ToolName, query string) ([]RankedHit, error)
