// latex 与 latexText 的单元测试，逐条对应 TS 的 latex.test.ts。
//
// The truth table is the support range in executable form: every row below is
// a documented conversion, and every entry in `OUTSIDE` is an input the module
// refuses to touch. A change to either side is a change to the contract in
// docs/cli/tui.mdx and should be reviewed as one.
//
// 来源：extensions/cli/src/ui/latex.test.ts
package ui

import (
	"strings"
	"testing"
)

var latexSupported = [][2]string{
	{"x^2", "x\u00b2"},
	{"x_i", "x\u1d62"},
	{"x_{i+1}", "x\u1d62\u208a\u2081"},
	{"x^2_1", "x\u2081\u00b2"},
	{"10^{-3}", "10\u207b\u00b3"},
	{"x_1 + x_2", "x\u2081 + x\u2082"},
	{"\\frac{1}{2}", "1/2"},
	{"\\frac{x+1}{y-1}", "(x+1)/(y-1)"},
	{"\\frac{a}{b}", "a/b"},
	{"\\dfrac{1}{2}", "1/2"},
	{"\\sqrt{x+1}", "\u221a(x+1)"},
	{"\\sqrt[3]{x}", "\u221bx"},
	{"\\sqrt[4]{2}", "\u221c2"},
	{"\\sqrt[n]{x}", "\u207f\u221ax"},
	{"\\alpha + \\beta = \\gamma", "\u03b1 + \u03b2 = \u03b3"},
	{"\\Gamma(x)", "\u0393(x)"},
	{"\\epsilon_0", "\u03f5\u2080"},
	{"a \\le b \\ne c", "a \u2264 b \u2260 c"},
	{"a \\cdot b \\times c", "a \u00b7 b \u00d7 c"},
	{"P(A \\mid B)", "P(A \u2223 B)"},
	{"f: X \\to Y", "f: X \u2192 Y"},
	{"\\sum_{i=1}^{n} i^2", "\u2211\u1d62\u208c\u2081\u207f i\u00b2"},
	{"\\int_0^1 x^2 dx", "\u222b\u2080\u00b9 x\u00b2 dx"},
	{"\\prod_{k=1}^{n} k", "\u220f\u2096\u208c\u2081\u207f k"},
	{"\\lim_{x \\to 0} \\frac{\\sin x}{x}", "lim[x\u21920] (sin x)/x"},
	{"\\max_i x", "max[i] x"},
	{"\\log_2 8", "log\u2082 8"},
	{"\\mathbb{R}^n", "\u211d\u207f"},
	{"\\vec{v}", "v\u20d7"},
	{"\\hat{x}", "x\u0302"},
	{"\\overline{AB}", "overline(AB)"},
	{"\\text{if } x > 0", "if x > 0"},
	{"\\binom{n}{k}", "(n choose k)"},
	{"x \\pmod{p}", "x (mod p)"},
	{"x \\bmod y", "x mod y"},
	{"\\sin^2 x + \\cos^2 x = 1", "sin\u00b2 x + cos\u00b2 x = 1"},
	{"e^{i\\pi} + 1 = 0", "e^(i\u03c0) + 1 = 0"},
	{"\\operatorname{argmax}_x f(x)", "argmax\u2093 f(x)"},
	{"\\left( x \\right)", "( x )"},
	{"\\boxed{5}", "[5]"},
	{"\\forall x \\in S", "\u2200 x \u2208 S"},
	{"\\partial f / \\partial x", "\u2202 f / \u2202 x"},
	{"\\% \\$ \\{ \\}", "% $ { }"},
	{"\\quad x", "x"},
	{"x \\not\\in S", "x \u2209 S"},
	{"a^{2} + b^{2} = c^{2}", "a\u00b2 + b\u00b2 = c\u00b2"},
	{"\\text{\u4e2d\u6587}", "\u4e2d\u6587"},
	{"\\begin{matrix} 1 & 2 \\\\ 3 & 4 \\end{matrix}", "1 2\n3 4"},
	{"\\begin{cases} x & x > 0 \\end{cases}", "{ x x > 0"},
	{"\\begin{aligned} x &= 1 \\\\ y &= 2 \\end{aligned}", "x = 1\ny = 2"},
	{"\\begin{eqnarray} a &= b \\\\[4pt] c &= d \\end{eqnarray}", "a = b\nc = d"},
}

var latexOutside = []string{
	"\\foo{x}",
	"\\foo",
	"\\frac{\\foo}{2}",
	"\\frac{1}{2",
	"x^",
	"_",
	"\\sqrt",
	"{}",
	"",
	"   ",
	strings.Repeat("x", 4001),
	strings.Repeat("\\frac{", 40) + "1" + strings.Repeat("}", 40),
}

var latexTextCases = [][2]string{
	{"The energy is $E = mc^2$ exactly.", "The energy is E = mc\u00b2 exactly."},
	{"So $a + b = c$ holds.", "So a + b = c holds."},
	{"$$a = b$$", "a = b"},
	{"A set $f(x)$ stays prose.", "A set f(x) stays prose."},
	{"$x^2$", "x\u00b2"},
	{"Costs $5 and $10 total.", "Costs $5 and $10 total."},
	{"Use $HOME and $PATH here.", "Use $HOME and $PATH here."},
	{"Prices $5 and $10, but $x^2$.", "Prices $5 and $10, but x\u00b2."},
	{"A code span `$x^2$` stays.", "A code span `$x^2$` stays."},
	{"Inline spans `a` and `$b^2$` stay.", "Inline spans `a` and `$b^2$` stay."},
	{
		"```\nconst x = $x^2$;\n```\nbut $y^2$ renders.",
		"```\nconst x = $x^2$;\n```\nbut y\u00b2 renders.",
	},
	{"An open fence:\n```\n$x^2$ stays.", "An open fence:\n```\n$x^2$ stays."},
	{"Escaped \\$x^2\\$ stays.", "Escaped \\$x^2\\$ stays."},
	{"Display: $$\\frac{a}{b}$$ done.", "Display: a/b done."},
	{"Display:\n$$\n\\frac{a}{b}\n$$\ndone.", "Display:\na/b\ndone."},
	{"Unbalanced $x^2 stays.", "Unbalanced $x^2 stays."},
	{"Trailing space $x^2 $ stays.", "Trailing space $x^2 $ stays."},
	{"Empty $$ stays.", "Empty $$ stays."},
	{"Unknown $\\foo$ stays.", "Unknown $\\foo$ stays."},
	{"CJK \u4e2d$x^2$\u6587 mix.", "CJK \u4e2dx\u00b2\u6587 mix."},
	{"\u4e2d\u6587 $\\frac{1}{2}$ \u6587\u5b57", "\u4e2d\u6587 1/2 \u6587\u5b57"},
	{"| $x^2$ | y |", "| x\u00b2 | y |"},
	{
		"Text with $x^2$ and $y_1$ and $z^3$.",
		"Text with x\u00b2 and y\u2081 and z\u00b3.",
	},
	{"Multi-line $$x^2 + y^2$$ end", "Multi-line x\u00b2 + y\u00b2 end"},
	{"`` $x^2$ `` stays.", "`` $x^2$ `` stays."},
	{"$\\alpha$ and $\\beta$", "\u03b1 and \u03b2"},
	{"No math here at all.", "No math here at all."},
}

func TestRenderLatex(t *testing.T) {
	t.Run("renders every supported construct", func(t *testing.T) {
		for _, row := range latexSupported {
			got, ok := RenderLatex(row[0])
			if !ok || got != row[1] {
				t.Fatalf("source %q: got %q ok=%v want %q", row[0], got, ok, row[1])
			}
		}
	})

	t.Run("returns undefined outside the subset rather than a partial rendering", func(t *testing.T) {
		for _, source := range latexOutside {
			if got, ok := RenderLatex(source); ok {
				t.Fatalf("source %q: expected unsupported, got %q", source, got)
			}
		}
	})

	t.Run("leaves literal text alone", func(t *testing.T) {
		if got, ok := RenderLatex("\u03b1 + \u03b2"); !ok || got != "\u03b1 + \u03b2" {
			t.Fatalf("greek: got %q ok=%v", got, ok)
		}
		if got, ok := RenderLatex("abc"); !ok || got != "abc" {
			t.Fatalf("abc: got %q ok=%v", got, ok)
		}
	})
}

func TestRenderLatexInText(t *testing.T) {
	t.Run("converts math spans and nothing else", func(t *testing.T) {
		for _, row := range latexTextCases {
			if got := RenderLatexInText(row[0]); got != row[1] {
				t.Fatalf("source %q: got %q want %q", row[0], got, row[1])
			}
		}
	})

	t.Run("keeps dollars that open a price, a shell variable or a plain word", func(t *testing.T) {
		cases := [][2]string{
			{"cost $5", "cost $5"},
			{"ranges $5-$10 and $10/$20", "ranges $5-$10 and $10/$20"},
			{"$HOME/bin", "$HOME/bin"},
			{"$x$", "$x$"},
			{"$HOME$", "$HOME$"},
		}
		for _, row := range cases {
			if got := RenderLatexInText(row[0]); got != row[1] {
				t.Fatalf("source %q: got %q want %q", row[0], got, row[1])
			}
		}
	})

	t.Run("is deterministic and idempotent", func(t *testing.T) {
		text := "Given $\\alpha_1$ and `$y$`, $$\n\\frac{a}{b}\n$$ then $c^2$."
		once := RenderLatexInText(text)
		if RenderLatexInText(text) != once {
			t.Fatal("not deterministic")
		}
		if RenderLatexInText(once) != once {
			t.Fatal("not idempotent")
		}
	})

	t.Run("returns the same string object content when there is no dollar", func(t *testing.T) {
		text := "plain narration without math"
		if got := RenderLatexInText(text); got != text {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("passes a long expression through untouched", func(t *testing.T) {
		source := "$$" + strings.Repeat("x^2 + ", 800) + "1$"
		if got := RenderLatexInText(source); got != source {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("handles a large mixed document in one pass", func(t *testing.T) {
		paragraph := "Values: $x_i$ and $\\frac{a}{b}$, a code span `$z$`, and $\\sum_{i=1}^{n} i$.\n"
		text := strings.Repeat(paragraph, 500)
		rendered := RenderLatexInText(text)
		if !strings.Contains(rendered, "\u2211") {
			t.Fatal("missing sum symbol")
		}
		if strings.Contains(rendered, "$x_i$") {
			t.Fatal("inline math not converted")
		}
		if !strings.Contains(rendered, "`$z$`") {
			t.Fatal("code span modified")
		}
	})
}
