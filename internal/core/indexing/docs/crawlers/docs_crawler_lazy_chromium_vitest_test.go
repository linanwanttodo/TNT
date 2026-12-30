// Chromium 抓取器懒加载行为测试。
// 来源：core/indexing/docs/crawlers/DocsCrawler.lazyChromium.vitest.ts
package crawlers

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// TS 用 vi.mock 观察 ChromiumCrawler/ChromiumInstaller 模块是否被构造；
// Go 没有动态 import，这里等价断言懒加载的 installer 字段在未开启时保持 nil。
func TestDocsCrawlerDoesNotConstructInstallerWhenNotOptedIn(t *testing.T) {
	crawler := NewDocsCrawler(nil, &core.TntConfig{Experimental: &core.ExperimentalConfig{}}, 0, 0, "")
	if crawler.chromiumInstaller != nil {
		t.Error("chromium installer should not be constructed")
	}
	if crawler.shouldUseChromium(context.Background()) {
		t.Error("shouldUseChromium should be false")
	}
	if crawler.chromiumInstaller != nil {
		t.Error("shouldUseChromium must not construct installer when not opted in")
	}
}

func TestDocsCrawlerDoesNotConstructInstallerWithoutExperimentalBlock(t *testing.T) {
	crawler := NewDocsCrawler(nil, &core.TntConfig{}, 0, 0, "")
	if crawler.shouldUseChromium(context.Background()) {
		t.Error("shouldUseChromium should be false")
	}
	if crawler.chromiumInstaller != nil {
		t.Error("chromium installer should not be constructed")
	}
}

func TestDocsCrawlerConstructsInstallerWhenOptedIn(t *testing.T) {
	crawler := NewDocsCrawler(nil, &core.TntConfig{
		Experimental: &core.ExperimentalConfig{UseChromiumForDocsCrawling: true},
	}, 0, 0, "")
	if crawler.chromiumInstaller == nil {
		t.Error("chromium installer should be constructed on opt-in")
	}
}

func TestDocsCrawlerDeclinesChromiumWhenNotInstalled(t *testing.T) {
	crawler := NewDocsCrawler(nil, &core.TntConfig{
		Experimental: &core.ExperimentalConfig{UseChromiumForDocsCrawling: true},
	}, 0, 0, "")
	if crawler.chromiumInstaller.IsInstalled() {
		t.Skip("Chromium is installed on this machine; not-installed case cannot be observed")
	}
	if crawler.shouldUseChromium(context.Background()) {
		t.Error("shouldUseChromium should be false when Chromium is not installed")
	}
}
