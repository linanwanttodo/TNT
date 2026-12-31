// 三种找代码方式的质量守卫。
//
// 单元测试只能问工具是否“返回了什么”，这里问的是是否返回了正确的东西，语料上的答案被钉死。
// 它跑在普通套件里，所以检索层一改（分块器、合并顺序、新重排器）就必须先在这里移动一个数字。
//
// 打分的两半只在生产使用的分块器下才有意义，所以拿不到 tree-sitter 语法的运行会跳过它们，
// 而不是拿另一种分块去对这套地板。查标注、查地板表与文档的那半在哪都跑。
//
// 来源：extensions/cli/eval/retrieval/retrievalEval.test.ts
package retrieval

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
)

func TestRetrievalBenchmarkSetup(t *testing.T) {
	t.Run("labels a line that still exists in the corpus", func(t *testing.T) {
		corpus := t.TempDir()
		if err := MaterializeCorpus(corpus); err != nil {
			t.Fatal(err)
		}
		_, problems := ResolveExpectations(corpus, Queries)
		whys := make([]string, 0, len(problems))
		for _, problem := range problems {
			whys = append(whys, problem.Why)
		}
		if len(whys) != 0 {
			t.Errorf("label problems = %v, want none", whys)
		}
	})

	t.Run("floors every bucket the query set covers, and no others", func(t *testing.T) {
		coveredSet := map[string]struct{}{}
		for _, query := range Queries {
			coveredSet[fmt.Sprintf("%s/%s", query.Tool, query.Track)] = struct{}{}
		}
		covered := make([]string, 0, len(coveredSet))
		for bucket := range coveredSet {
			covered = append(covered, bucket)
		}
		sort.Strings(covered)
		floored := make([]string, 0, len(Floors))
		for bucket := range Floors {
			floored = append(floored, bucket)
		}
		sort.Strings(floored)
		if strings.Join(floored, ",") != strings.Join(covered, ",") {
			t.Errorf("floors = %v, covered = %v", floored, covered)
		}
	})

	t.Run("documents the floors it enforces", func(t *testing.T) {
		rowPattern := regexp.MustCompile(`(?m)^\|\s*([A-Za-z]+\/[a-z-]+)\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)\s*\|`)
		documented := map[string]string{}
		for _, row := range rowPattern.FindAllStringSubmatch(EvalDoc, -1) {
			documented[row[1]] = row[2] + "|" + row[3]
		}
		missing := []string{}
		wrong := []string{}
		for bucket, floor := range Floors {
			value, ok := documented[bucket]
			if !ok {
				missing = append(missing, bucket)
				continue
			}
			if want := fmt.Sprintf("%v|%v", floor.RecallAt, floor.MRR); value != want {
				wrong = append(wrong, fmt.Sprintf("%s: EVAL.md says %s, the guard enforces %v/%v", bucket, value, floor.RecallAt, floor.MRR))
			}
		}
		if len(missing) != 0 {
			t.Errorf("missing = %v", missing)
		}
		if len(wrong) != 0 {
			t.Errorf("wrong = %v", wrong)
		}
		if len(documented) != len(Floors) {
			t.Errorf("documented = %d, floors = %d", len(documented), len(Floors))
		}
	})
}

// onlyTreeSitterChunks 只在真实解析语料的分块器下继续，否则跳过。
func onlyTreeSitterChunks(t *testing.T, run BenchmarkRun) {
	if run.Grammars.Chunker != chunkerTreeSitter {
		t.Skipf("chunker is %s (%s); scored assertions need real tree-sitter chunks", run.Grammars.Chunker, run.Grammars.Note)
	}
}

func TestRetrievalBenchmark(t *testing.T) {
	// 基准会写 config.yaml 到全局目录；测试必须把它圈在临时目录里，不能碰真实用户目录。
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	run, err := RunBenchmark(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run.Dir) })

	t.Run("recalls at least as well as the last measured run", func(t *testing.T) {
		onlyTreeSitterChunks(t, run)
		failures := []string{}
		for bucket, score := range run.Scores {
			floor, ok := Floors[bucket]
			if !ok {
				continue
			}
			if score.RecallAt < floor.RecallAt {
				failures = append(failures, fmt.Sprintf("%s: recall@%d %.3f below the %v floor", bucket, RecallAt, score.RecallAt, floor.RecallAt))
			}
			if score.MRR < floor.MRR {
				failures = append(failures, fmt.Sprintf("%s: mrr %.3f below the %v floor", bucket, score.MRR, floor.MRR))
			}
		}
		if len(failures) != 0 {
			t.Errorf("failures = %v\n%s", failures, FormatReport(run))
		}
	})

	t.Run("is answered well enough to be believed", func(t *testing.T) {
		onlyTreeSitterChunks(t, run)
		if len(run.Outcomes) == 0 {
			t.Fatal("no outcomes recorded")
		}
		answered := 0
		for _, outcome := range run.Outcomes {
			if outcome.Recalled {
				answered++
			}
		}
		if ratio := float64(answered) / float64(len(run.Outcomes)); ratio < 0.6 {
			t.Errorf("answered ratio = %.3f, want >= 0.6", ratio)
		}
	})
}
