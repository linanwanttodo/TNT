// 文档抓取页数上限测试。
// 来源：core/indexing/docs/crawlers/docsPageCap.vitest.ts
package crawlers

import (
	"context"
	"fmt"
	"net/url"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestDocsCrawlerPageCapDefaultsAndClamping(t *testing.T) {
	byDefault := NewDocsCrawler(nil, &core.TntConfig{}, 0, 0, "")
	if byDefault.maxRequestsPerCrawl != 500 {
		t.Errorf("default maxRequestsPerCrawl = %d, want 500", byDefault.maxRequestsPerCrawl)
	}
	if MAX_DOCS_PAGES_PER_CRAWL != 500 {
		t.Errorf("MAX_DOCS_PAGES_PER_CRAWL = %d, want 500", MAX_DOCS_PAGES_PER_CRAWL)
	}
	clamped := NewDocsCrawler(nil, &core.TntConfig{}, 4, 5000, "")
	if clamped.maxRequestsPerCrawl != 500 {
		t.Errorf("clamped maxRequestsPerCrawl = %d, want 500", clamped.maxRequestsPerCrawl)
	}
	smaller := NewDocsCrawler(nil, &core.TntConfig{}, 4, 25, "")
	if smaller.maxRequestsPerCrawl != 25 {
		t.Errorf("smaller maxRequestsPerCrawl = %d, want 25", smaller.maxRequestsPerCrawl)
	}
}

func TestGitHubCrawlerStopsAtPageCap(t *testing.T) {
	startURL, err := url.Parse("https://github.com/owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	crawler := NewGitHubCrawler(startURL, nil, 500)
	crawler.defaultBranchFn = func(context.Context, string, string) (string, error) {
		return "main", nil
	}
	crawler.repoPathsFn = func(context.Context, string, string, string) ([]string, error) {
		paths := make([]string, 0, 600)
		for i := 0; i < 600; i++ {
			paths = append(paths, fmt.Sprintf("docs/page-%d.md", i))
		}
		return paths, nil
	}
	crawler.fileContentFn = func(context.Context, string, string, string) (string, error) {
		return "# hi", nil
	}
	pages, err := crawler.Crawl(context.Background())
	if err != nil {
		t.Fatalf("crawl: %v", err)
	}
	if len(pages) != 500 {
		t.Errorf("pages = %d, want 500", len(pages))
	}
}
