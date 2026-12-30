// Chromium 文档抓取器与 Chromium 安装器。
// 来源：core/indexing/docs/crawlers/ChromiumCrawler.ts
package crawlers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ChromiumCrawler 用无头浏览器抓取动态站点。
type ChromiumCrawler struct {
	startURL            *url.URL
	maxRequestsPerCrawl int
	maxDepth            int
	curCrawlCount       int
}

// LINK_GROUP_SIZE 是每批处理的链接分组大小。
const linkGroupSize = 2

// NewChromiumCrawler 创建抓取器。
func NewChromiumCrawler(startURL *url.URL, maxRequestsPerCrawl, maxDepth int) *ChromiumCrawler {
	return &ChromiumCrawler{startURL: startURL, maxRequestsPerCrawl: maxRequestsPerCrawl, maxDepth: maxDepth}
}

// SetUseChromiumForDocsCrawling 把开关写入 config.json / config.yaml。
func (c *ChromiumCrawler) SetUseChromiumForDocsCrawling(useChromiumForDocsCrawling bool) {
	util.EditConfigFile(
		func(config core.SerializedTntConfig) core.SerializedTntConfig {
			experimental := core.ExperimentalConfig{}
			if config.Experimental != nil {
				experimental = *config.Experimental
			}
			experimental.UseChromiumForDocsCrawling = useChromiumForDocsCrawling
			config.Experimental = &experimental
			return config
		},
		func(config map[string]any) map[string]any {
			experimental, _ := config["experimental"].(map[string]any)
			if experimental == nil {
				experimental = map[string]any{}
			}
			experimental["useChromiumForDocsCrawling"] = useChromiumForDocsCrawling
			config["experimental"] = experimental
			return config
		},
	)
}

// Crawl 抓取页面。
// shortcut: 无 puppeteer 等价运行时（未引入 chromium 自动化库），Chromium 抓取返回错误；
// 需要浏览器渲染的站点抓取时再接入 headless Chromium 驱动。
func (c *ChromiumCrawler) Crawl(ctx context.Context) ([]PageData, error) {
	return nil, errors.New("Chromium crawler is not available in this build")
}

// ChromiumInstaller 负责检测与安装 Chromium。
type ChromiumInstaller struct {
	ide    core.IDE
	config *core.TntConfig
}

// NewChromiumInstaller 创建安装器。
// shortcut: 无 Chromium 下载器，因此不在构造时后台启动下载；保留 ShouldInstallOnStartup 判定。
func NewChromiumInstaller(ide core.IDE, config *core.TntConfig) *ChromiumInstaller {
	return &ChromiumInstaller{ide: ide, config: config}
}

// IsInstalled 判断 Chromium 二进制是否存在。
func (c *ChromiumInstaller) IsInstalled() bool {
	_, err := os.Stat(util.GetChromiumPath())
	return err == nil
}

// ShouldInstallOnStartup 判断启动时是否应自动安装。
func (c *ChromiumInstaller) ShouldInstallOnStartup() bool {
	return !c.IsInstalled() && c.config != nil && c.config.Experimental != nil && c.config.Experimental.UseChromiumForDocsCrawling
}

// ShouldProposeUseChromiumOnCrawlFailure 判断抓取失败后是否提议安装 Chromium。
func (c *ChromiumInstaller) ShouldProposeUseChromiumOnCrawlFailure() bool {
	if c.config == nil || c.config.Experimental == nil {
		return true
	}
	return c.config.Experimental.UseChromiumForDocsCrawling
}

// ProposeAndAttemptInstall 询问用户并尝试安装，返回是否安装成功。
func (c *ChromiumInstaller) ProposeAndAttemptInstall(ctx context.Context, site string) bool {
	accepted, err := c.ProposeInstall(ctx, site)
	if err != nil || !accepted {
		return false
	}
	return c.Install(ctx)
}

// Install 尝试安装 Chromium。
// shortcut: 未接入 puppeteer-chromium-resolver 等价下载器，安装直接失败并关闭开关。
func (c *ChromiumInstaller) Install(ctx context.Context) bool {
	fmt.Println("Error installing Chromium : downloader is not available")
	fmt.Println("Setting 'useChromiumForDocsCrawling' to 'false' in config.json")
	(&ChromiumCrawler{}).SetUseChromiumForDocsCrawling(false)
	if c.ide != nil {
		_, _ = c.ide.ShowToast(ctx, "error", "Failed to install Chromium")
	}
	return false
}

func (c *ChromiumInstaller) ProposeInstall(ctx context.Context, site string) (bool, error) {
	msg := fmt.Sprintf("Unable to crawl documentation site: \"%s\".", site) +
		"We recommend installing Chromium. " +
		"Download progress can be viewed in the developer console."
	actionMsg := "Install Chromium"
	res, err := c.ide.ShowToast(ctx, "warning", msg, actionMsg)
	if err != nil {
		return false, err
	}
	return res == actionMsg, nil
}
