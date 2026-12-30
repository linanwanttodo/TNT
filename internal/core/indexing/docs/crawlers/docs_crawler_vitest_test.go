// DocsCrawler 集成测试（TS 中整组 skipped：抓取真实站点/下载 Chromium）。
// 来源：core/indexing/docs/crawlers/DocsCrawler.vitest.ts
package crawlers

import "testing"

func TestDocsCrawlerGitHubLive(t *testing.T) {
	t.Skip("skip: 需要访问 github.com 并带 token，保持与 TS describe.skip 一致")
}

func TestDocsCrawlerChromiumLive(t *testing.T) {
	t.Skip("skip: 需要下载 Chromium 并抓取真实站点，保持与 TS describe.skip 一致")
}

func TestDocsCrawlerCheerioLiveStaticSite(t *testing.T) {
	t.Skip("skip: 需要访问 https://amplified.dev/，保持与 TS describe.skip 一致")
}
