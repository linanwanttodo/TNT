// 文档抓取入口：按站点类型选择 GitHub / Chromium / Cheerio 抓取器。
// 来源：core/indexing/docs/crawlers/DocsCrawler.ts
package crawlers

import (
	"context"
	"net/url"

	"github.com/linanwanttodo/TNT/internal/core"
)

// PageData 是一张已抓取的文档页面。
type PageData struct {
	URL     string
	Path    string
	Content string
}

// DocsCrawlerType 是实际使用的抓取器类型。
type DocsCrawlerType string

const (
	DocsCrawlerCheerio  DocsCrawlerType = "cheerio"
	DocsCrawlerChromium DocsCrawlerType = "chromium"
	DocsCrawlerGitHub   DocsCrawlerType = "github"
)

// MAX_DOCS_PAGES_PER_CRAWL 是单次抓取的硬页数上限，避免宽站点无限索引。
const MAX_DOCS_PAGES_PER_CRAWL = 500

// DocsCrawler 根据配置选择抓取策略。
type DocsCrawler struct {
	ide                 core.IDE
	config              *core.TntConfig
	maxDepth            int
	maxRequestsPerCrawl int
	githubToken         string
	chromiumInstaller   *ChromiumInstaller
}

// NewDocsCrawler 创建抓取入口；maxDepth<=0 默认 4，maxRequestsPerCrawl<=0 默认 500。
func NewDocsCrawler(ide core.IDE, cfg *core.TntConfig, maxDepth, maxRequestsPerCrawl int, githubToken string) *DocsCrawler {
	if maxDepth <= 0 {
		maxDepth = 4
	}
	if maxRequestsPerCrawl <= 0 {
		maxRequestsPerCrawl = MAX_DOCS_PAGES_PER_CRAWL
	}
	crawler := &DocsCrawler{
		ide:                 ide,
		config:              cfg,
		maxDepth:            maxDepth,
		maxRequestsPerCrawl: minInt(maxRequestsPerCrawl, MAX_DOCS_PAGES_PER_CRAWL),
		githubToken:         githubToken,
	}
	if crawler.experimentalChromium() {
		// 显式开启 Chromium 才懒加载安装器（对应 TS 的动态 import）。
		_ = crawler.getChromiumInstaller()
	}
	return crawler
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (c *DocsCrawler) experimentalChromium() bool {
	return c.config != nil && c.config.Experimental != nil && c.config.Experimental.UseChromiumForDocsCrawling
}

func (c *DocsCrawler) getChromiumInstaller() *ChromiumInstaller {
	if c.chromiumInstaller == nil {
		c.chromiumInstaller = NewChromiumInstaller(c.ide, c.config)
	}
	return c.chromiumInstaller
}

func (c *DocsCrawler) shouldUseChromium(ctx context.Context) bool {
	if !c.experimentalChromium() {
		return false
	}
	return c.getChromiumInstaller().IsInstalled()
}

// Crawl 抓取站点并返回页面与实际使用的抓取器类型。
func (c *DocsCrawler) Crawl(ctx context.Context, startURL *url.URL) ([]PageData, DocsCrawlerType, error) {
	if startURL.Host == "github.com" {
		token := c.githubToken
		var tokenPtr *string
		if token != "" {
			tokenPtr = &token
		}
		pages, err := NewGitHubCrawler(startURL, tokenPtr, c.maxRequestsPerCrawl).Crawl(ctx)
		return pages, DocsCrawlerGitHub, err
	}

	if c.shouldUseChromium(ctx) {
		pages, err := NewChromiumCrawler(startURL, c.maxRequestsPerCrawl, c.maxDepth).Crawl(ctx)
		return pages, DocsCrawlerChromium, err
	}

	pages, err := NewCheerioCrawler(startURL, c.maxRequestsPerCrawl, c.maxDepth).Crawl(ctx)
	if err != nil {
		return pages, DocsCrawlerCheerio, err
	}
	didCrawlSinglePage := len(pages) > 0

	installer := c.getChromiumInstaller()
	shouldPropose := !didCrawlSinglePage && installer.ShouldProposeUseChromiumOnCrawlFailure()
	if shouldPropose {
		didInstall := installer.ProposeAndAttemptInstall(ctx, startURL.String())
		if didInstall {
			if c.ide != nil {
				_, _ = c.ide.ShowToast(ctx, "info", "Successfully installed Chromium! Retrying crawl of: "+startURL.String())
			}
			chromiumPages, chromiumErr := NewChromiumCrawler(startURL, c.maxRequestsPerCrawl, c.maxDepth).Crawl(ctx)
			return chromiumPages, DocsCrawlerChromium, chromiumErr
		}
	}
	return pages, DocsCrawlerCheerio, nil
}
