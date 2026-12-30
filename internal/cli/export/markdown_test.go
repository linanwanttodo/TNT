// Markdown 渲染与 diff 识别测试。
// 来源：extensions/cli/src/export/markdown.test.ts
package export

import (
	"strings"
	"testing"
)

func TestRenderMarkdownBlocks(t *testing.T) {
	if got := RenderMarkdown("```ts\nconst a = 1 < 2;\n```"); got != `<pre class="code"><code class="language-ts">const a = 1 &lt; 2;</code></pre>` {
		t.Fatalf("fenced = %q", got)
	}
	if got := RenderMarkdown("```\nline\n"); got != `<pre class="code"><code>line</code></pre>` {
		t.Fatalf("unclosed fence = %q", got)
	}
	html := RenderMarkdown("```diff\n--- a/x\n+++ b/x\n-old\n+new\n```")
	for _, want := range []string{
		`<span class="diff-meta">--- a/x</span>`,
		`<span class="diff-del">-old</span>`,
		`<span class="diff-add">+new</span>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("diff html missing %q: %s", want, html)
		}
	}
	if html := RenderMarkdown("```\n@@ -1,1 +1,1 @@\n-a\n+b\n```"); !strings.Contains(html, `<pre class="code diff">`) {
		t.Errorf("looks-like diff = %s", html)
	}
	html = RenderMarkdown("## Title\n\n---\n\n> quoted\n\n- one\n- two\n\n1. first\n")
	for _, want := range []string{
		"<h2>Title</h2>",
		"<hr>",
		"<blockquote><p>quoted</p></blockquote>",
		"<ul><li>one</li><li>two</li></ul>",
		"<ol><li>first</li></ol>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("blocks missing %q: %s", want, html)
		}
	}
	if got := RenderMarkdown("one\ntwo\n\nthree"); got != "<p>one two</p>\n<p>three</p>" {
		t.Fatalf("paragraph = %q", got)
	}
	if got := RenderMarkdown("- one\n  continued\n- two"); got != "<ul><li>one continued</li><li>two</li></ul>" {
		t.Fatalf("wrapped list = %q", got)
	}
}

func TestRenderMarkdownEscaping(t *testing.T) {
	html := RenderMarkdown(`<script>alert("x")</script>`)
	if strings.Contains(html, "<script") || !strings.Contains(html, "&lt;script&gt;") {
		t.Errorf("script escape = %s", html)
	}
	if html := RenderMarkdown(`<img src=x onerror="alert(1)">`); strings.Contains(html, "<img") {
		t.Errorf("img escape = %s", html)
	}
	if html := RenderMarkdown("use `<script>` here"); !strings.Contains(html, "<code>&lt;script&gt;</code>") {
		t.Errorf("inline code escape = %s", html)
	}
	html = RenderInline("[click](javascript:alert(1))")
	if strings.Contains(html, "<a ") || !strings.Contains(html, "[click](javascript:alert(1))") {
		t.Errorf("javascript link = %s", html)
	}
	html = RenderInline("[docs](https://example.com/a?b=1&c=2) [mail](mailto:someone@example.com) [run](command:tnt.openAgent)")
	for _, want := range []string{
		`<a href="https://example.com/a?b=1&amp;c=2" rel="noreferrer noopener" target="_blank">docs</a>`,
		`<a href="mailto:someone@example.com" rel="noreferrer noopener" target="_blank">mail</a>`,
		"[run](command:tnt.openAgent)",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("links missing %q: %s", want, html)
		}
	}
	if strings.Contains(html, `href="command:`) {
		t.Errorf("command link leaked: %s", html)
	}
}

func TestRenderInline(t *testing.T) {
	if got := RenderInline("**b** *i* ~~s~~"); got != "<strong>b</strong> <em>i</em> <del>s</del>" {
		t.Fatalf("emphasis = %q", got)
	}
	if got := RenderInline("see [docs](https://example.com/a?b=1&c=2)"); got != `see <a href="https://example.com/a?b=1&amp;c=2" rel="noreferrer noopener" target="_blank">docs</a>` {
		t.Fatalf("link = %q", got)
	}
	if got := RenderInline("`**not bold**`"); got != "<code>**not bold**</code>" {
		t.Fatalf("code span = %q", got)
	}
}

func TestDiffDetection(t *testing.T) {
	if !LooksLikeDiff("diff --git a/x b/x\nindex 1..2") {
		t.Error("git header should look like diff")
	}
	if !LooksLikeDiff("@@ -1,2 +1,2 @@\n-a\n+b") {
		t.Error("hunk should look like diff")
	}
	if !LooksLikeDiff("--- a/x\n+++ b/x\n text") {
		t.Error("file header pair should look like diff")
	}
	if LooksLikeDiff("total 8\ndrwxr-xr-x 2 root root") {
		t.Error("ordinary output should not look like diff")
	}
	if LooksLikeDiff("rm -rf build") {
		t.Error("rm -rf should not look like diff")
	}
	if got := RenderDiffLines("-\x1b[31mold\x1b[0m"); got != `<span class="diff-del">-old</span>` {
		t.Fatalf("diff line strip = %q", got)
	}
}
