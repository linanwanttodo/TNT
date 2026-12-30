// LaTeX 渲染预算测试，逐条对应 TS 的 latex.perf.test.ts。
//
// A budget, not a benchmark suite: the scanner is a single linear pass, and the
// bound is loose enough that a slow CI box passes while a quadratic rewrite
// does not. The measured value is printed so a regression is visible in the log
// before it fails.
//
// 来源：extensions/cli/src/ui/latex.perf.test.ts
package ui

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

const latexPerfBudget = 2 * time.Second

func medianDuration(values []time.Duration) time.Duration {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if len(sorted) == 0 {
		return 0
	}
	return sorted[len(sorted)/2]
}

func measureDuration(run func()) time.Duration {
	samples := make([]time.Duration, 0, 5)
	for attempt := 0; attempt < 5; attempt++ {
		start := time.Now()
		run()
		samples = append(samples, time.Since(start))
	}
	return medianDuration(samples)
}

func TestLatexRenderingBudget(t *testing.T) {
	paragraph := "The loss is $L = \\frac{1}{n} \\sum_{i=1}^{n} (y_i - \\hat{y}_i)^2$ and " +
		"the bound is $O(n \\log n)$ for `$code$` and plain prose.\n"
	document := strings.Repeat(paragraph, 1600)
	expressions := make([]string, 0, 2000)
	for index := 0; index < 2000; index++ {
		expressions = append(expressions, fmt.Sprintf("$%d^2 + \\alpha_%d$", index, index%10))
	}
	expressionList := strings.Join(expressions, " ")

	t.Run("renders a 200 KB document within budget", func(t *testing.T) {
		if len(document) <= 200_000 {
			t.Fatalf("document too small: %d", len(document))
		}
		rendered := RenderLatexInText(document)
		if !strings.Contains(rendered, "\u2211") {
			t.Fatal("missing sum symbol")
		}
		elapsed := measureDuration(func() { RenderLatexInText(document) })
		t.Logf("latex: %d B document, %.1f ms", len(document), float64(elapsed.Microseconds())/1000.0)
		if elapsed >= latexPerfBudget {
			t.Fatalf("document render took %v, budget %v", elapsed, latexPerfBudget)
		}
	})

	t.Run("renders 2000 expressions within budget", func(t *testing.T) {
		parts := strings.Split(expressionList, " ")
		elapsed := measureDuration(func() {
			for _, source := range parts {
				if len(source) >= 2 {
					RenderLatex(source[1 : len(source)-1])
				}
			}
		})
		t.Logf("latex: 2000 expressions, %.1f ms", float64(elapsed.Microseconds())/1000.0)
		if elapsed >= latexPerfBudget {
			t.Fatalf("expression render took %v, budget %v", elapsed, latexPerfBudget)
		}
	})
}
