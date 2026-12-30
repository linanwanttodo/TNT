// 基准运行本身：铺开语料、对它建索引、按标注的问题逐个问工具，再给回来的答案打分。
//
// 打分不需要模型或 key。没有配置嵌入模型时 CodebaseSearch 答的就是全文索引，所以被评分的
// 轨道是任何机器都能复现的。语义轨道只在 TNT_EVAL_EMBEDDINGS=1 且嵌入模型可达时才跑，并在
// 报告里说明，而不是安静地通过。
//
// 来源：extensions/cli/eval/retrieval/harness.ts
package retrieval

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

//go:embed testdata/corpus
var corpusEmbed embed.FS

//go:embed testdata/EVAL.md
var evalDoc string

// EvalDoc 是 EVAL.md 的内容（编译期嵌入），供“地板有文档”守卫读取。
var EvalDoc = evalDoc

const corpusEmbedRoot = "testdata/corpus"

// EvalChunkFamily 说明 Go 索引器分块方式（无 tree-sitter wasm 可链接）。
const (
	chunkerTreeSitter = "tree-sitter"
	chunkerFallback   = "fallback"
)

// 一个只有 codebase 上下文提供者、没有嵌入模型的配置：索引器仍会切块并填全文表。
const lexicalConfig = `name: retrieval-eval
version: 0.0.1
models:
  - name: eval-chat
    provider: openai
    model: gpt-4o-mini
    roles:
      - chat
    apiKey: not-used-by-the-index
context:
  - provider: codebase
`

const semanticConfig = lexicalConfig + `  - provider: codebase
    embeddingModel:
      provider: transformers.js
      model: all-MiniLM-L6-v2
`

// 每个文件一个绝对时间戳：Glob 按修改时间排序，运行不能漂移。
const stamped = int64(1700000000000)

// GrammarState 记录分块器的选择。
type GrammarState struct {
	// Chunker 为 tree-sitter 表示真实解析了语料，fallback 表示按行。
	Chunker string
	Note    string
}

// ensureGrammars 判断本次运行能否用 tree-sitter 语法分块。
//
// shortcut: Go 索引器按行分块、没有 tree-sitter wasm 可链接，恒返回 fallback，评分用例跳过；Go 侧接入语法分块时升级。
func ensureGrammars(workDir string) GrammarState {
	if os.Getenv("TNT_EVAL_GRAMMARS") == "0" {
		return GrammarState{Chunker: chunkerFallback, Note: "grammar lookup was turned off for this run"}
	}
	return GrammarState{
		Chunker: chunkerFallback,
		Note:    "the Go indexer chunks by line; there is no tree-sitter grammar to link",
	}
}

// StagedRun 是一次运行创建的全部目录。
type StagedRun struct {
	// Dir 是本次运行创建的一切，删掉它就是整个清理。
	Dir string
	// Root 是铺开的语料副本，工具指向的就是它。
	Root string
	// WorkDir 是本轮运行的工作目录。
	WorkDir string
}

// MaterializeCorpus 把嵌入的语料写到 target，供测试直接读取。
func MaterializeCorpus(target string) error {
	return fs.WalkDir(corpusEmbed, corpusEmbedRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, corpusEmbedRoot)
		rel = strings.TrimPrefix(rel, "/")
		out := target
		if rel != "" {
			out = filepath.Join(target, filepath.FromSlash(rel))
		}
		if entry.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, err := corpusEmbed.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	})
}

func stageCorpus() (StagedRun, error) {
	// 在创建目录的唯一边界处解析真实路径，工具指向的目录与索引汇报的目录从一开始就是同一拼写。
	base, err := os.MkdirTemp("", "tnt-retrieval-eval-")
	if err != nil {
		return StagedRun{}, err
	}
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}
	root := filepath.Join(base, "corpus")
	workDir := filepath.Join(base, "work")
	if err := MaterializeCorpus(root); err != nil {
		return StagedRun{}, err
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return StagedRun{}, err
	}
	for index, rel := range CorpusFiles(root) {
		at := time.UnixMilli(stamped + int64(index)*1000)
		full := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.Chtimes(full, at, at)
	}
	return StagedRun{Dir: base, Root: root, WorkDir: workDir}, nil
}

func writeConfig(semantic bool) error {
	home := util.Env.ContinueHome()
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	contents := lexicalConfig
	if semantic {
		contents = semanticConfig
	}
	return os.WriteFile(filepath.Join(home, "config.yaml"), []byte(contents), 0o644)
}

// IndexProbe 单独测量全文索引是否作答。
type IndexProbe struct {
	HasIndex      bool     `json:"hasIndex"`
	ControlHits   int      `json:"controlHits"`
	ControlSample []string `json:"controlSample"`
}

// BenchmarkRun 是一次基准运行的结果。
type BenchmarkRun struct {
	StagedRun
	Semantic      bool                   `json:"semantic"`
	Grammars      GrammarState           `json:"grammars"`
	Timings       map[string]int64       `json:"timings"`
	IndexProbe    IndexProbe             `json:"indexProbe"`
	Outcomes      []QueryOutcome         `json:"outcomes"`
	Scores        map[string]BucketScore `json:"scores"`
	LabelProblems []string               `json:"labelProblems"`
}

func builtInTool(name string) *tools.Tool {
	for _, tool := range tools.AllBuiltInTools() {
		if tool.Name == name {
			return tool
		}
	}
	return nil
}

func runTool(ctx context.Context, name string, args map[string]any) (string, error) {
	tool := builtInTool(name)
	if tool == nil {
		return "", fmt.Errorf("tool %s is not available", name)
	}
	result, err := tool.Run(args, &tools.ToolRunContext{Signal: ctx})
	if err != nil {
		return "", err
	}
	return tools.ToolResultContent(result), nil
}

// ask 按工具自己给模型看的答案形态问一个问题。
func ask(ctx context.Context, tool string, query, root string, service *retrieval.RetrievalService) ([]RankedHit, error) {
	switch tool {
	case string(ToolCodebaseSearch):
		raw := service.Search(ctx, query, RecallAt)
		hits := make([]RetrievalHitInput, 0, len(raw))
		for _, hit := range raw {
			hits = append(hits, RetrievalHitInput{Filepath: hit.Filepath, StartLine: hit.StartLine, EndLine: hit.EndLine})
		}
		return FromRetrievalHits(root, hits)
	case string(ToolSearch):
		output, err := runTool(ctx, "Search", map[string]any{
			"pattern":    query,
			"path":       root,
			"head_limit": 200,
		})
		if err != nil {
			return nil, err
		}
		return FromSearchOutput(root, output)
	default:
		output, err := runTool(ctx, "Glob", map[string]any{
			"pattern": query,
			"path":    root,
		})
		if err != nil {
			return nil, err
		}
		return FromGlobOutput(root, output)
	}
}

// RunBenchmark 跑完整的一次基准。
func RunBenchmark(ctx context.Context) (BenchmarkRun, error) {
	semantic := os.Getenv("TNT_EVAL_EMBEDDINGS") == "1"
	staged, err := stageCorpus()
	if err != nil {
		return BenchmarkRun{}, err
	}
	grammars := ensureGrammars(staged.WorkDir)
	if err := writeConfig(semantic); err != nil {
		return BenchmarkRun{}, err
	}
	resolved, problems := ResolveExpectations(staged.Root, Queries)
	outcomes := []QueryOutcome{}
	probe := IndexProbe{ControlSample: []string{}}

	previousCwd, _ := os.Getwd()
	_ = os.Chdir(staged.WorkDir)
	indexStart := time.Now()
	indexMs := int64(0)
	queryMs := int64(0)
	func() {
		defer func() { _ = os.Chdir(previousCwd) }()
		service := retrieval.GetRetrievalService(ctx, staged.Root)
		service.EnsureIndexed(ctx)
		indexMs = time.Since(indexStart).Milliseconds()

		// TtlCache 在三个语料文件里都出现，任何建成的索引都该答得出；样例用来区分
		// “索引是空的”与“路径拼写和标注对不上”。
		control := []RankedHit{}
		if raw := service.Search(ctx, "TtlCache", RecallAt); len(raw) > 0 {
			inputs := make([]RetrievalHitInput, 0, len(raw))
			for _, hit := range raw {
				inputs = append(inputs, RetrievalHitInput{Filepath: hit.Filepath, StartLine: hit.StartLine, EndLine: hit.EndLine})
			}
			if mapped, err := FromRetrievalHits(staged.Root, inputs); err == nil {
				control = mapped
			}
		}
		sample := []string{}
		for _, hit := range control {
			sample = append(sample, hit.File)
			if len(sample) == 3 {
				break
			}
		}
		probe = IndexProbe{HasIndex: service.HasIndex(ctx), ControlHits: len(control), ControlSample: sample}

		queryStart := time.Now()
		for _, query := range Queries {
			expectations := resolved[query.ID]
			if len(expectations) == 0 {
				continue // 已作为标注问题报告
			}
			hits, askErr := ask(ctx, string(query.Tool), query.Query, staged.Root, service)
			if askErr != nil {
				problems = append(problems, LabelProblem{Why: fmt.Sprintf("%s: %v", query.ID, askErr)})
				continue
			}
			outcomes = append(outcomes, ScoreQuery(query, expectations, hits, RecallAt))
		}
		queryMs = time.Since(queryStart).Milliseconds()
	}()

	labelProblems := []string{}
	for _, problem := range problems {
		labelProblems = append(labelProblems, problem.Why)
	}
	return BenchmarkRun{
		StagedRun:     staged,
		Semantic:      semantic,
		Grammars:      grammars,
		Timings:       map[string]int64{"indexMs": indexMs, "queryMs": queryMs},
		IndexProbe:    probe,
		Outcomes:      outcomes,
		Scores:        ScoreBuckets(outcomes),
		LabelProblems: labelProblems,
	}, nil
}

func padEnd(text string, width int) string {
	if len(text) >= width {
		return text
	}
	return text + strings.Repeat(" ", width-len(text))
}

func padStart(text string, width int) string {
	if len(text) >= width {
		return text
	}
	return strings.Repeat(" ", width-len(text)) + text
}

// FormatReport 把一次运行排成给人读的报告。
func FormatReport(run BenchmarkRun) string {
	buckets := make([]string, 0, len(run.Scores))
	for bucket := range run.Scores {
		buckets = append(buckets, bucket)
	}
	sort.Strings(buckets)
	lines := []string{}
	for _, bucket := range buckets {
		score := run.Scores[bucket]
		lines = append(lines, fmt.Sprintf("%s queries=%s  recall@%d=%.3f  mrr=%.3f  lines=%.3f",
			padEnd(bucket, 28),
			padStart(fmt.Sprintf("%d", score.Queries), 2),
			RecallAt,
			score.RecallAt,
			score.MRR,
			score.LineCoverage))
	}
	missed := []string{}
	for _, outcome := range run.Outcomes {
		if outcome.Recalled {
			continue
		}
		encoded, _ := json.Marshal(outcome.Expectations)
		joined := strings.Join(outcome.Sample, " | ")
		if joined == "" {
			joined = "(nothing)"
		}
		missed = append(missed,
			fmt.Sprintf("  miss %s: %s\n    answered %d file(s): %s", outcome.ID, encoded, outcome.ReturnedFiles, joined))
	}

	header := fmt.Sprintf("retrieval benchmark (%s track, %s chunker, index %dms, queries %dms)",
		trackName(run.Semantic), run.Grammars.Chunker, run.Timings["indexMs"], run.Timings["queryMs"])
	probe := fmt.Sprintf("index probe: hasIndex=%t control hits=%d [%s]",
		run.IndexProbe.HasIndex, run.IndexProbe.ControlHits, strings.Join(run.IndexProbe.ControlSample, " | "))
	out := append([]string{header, probe}, lines...)
	if len(missed) > 0 {
		out = append(out, "")
		out = append(out, "missed queries:")
		out = append(out, missed...)
	}
	if len(run.LabelProblems) > 0 {
		out = append(out, "")
		out = append(out, "label problems:")
		out = append(out, run.LabelProblems...)
	}
	return strings.Join(out, "\n")
}

func trackName(semantic bool) string {
	if semantic {
		return "semantic"
	}
	return "lexical"
}
