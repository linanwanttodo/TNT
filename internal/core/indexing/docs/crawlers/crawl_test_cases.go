// 文档抓取测试用例站点列表。
// 来源：core/indexing/docs/crawlers/crawl-test-cases.ts
package crawlers

// CommonDocsRepos 是常见的 GitHub 文档仓库地址。
var CommonDocsRepos = []string{
	"https://github.com/996icu/996.ICU",
	"https://github.com/sindresorhus/awesome",
	"https://github.com/twbs/bootstrap",
	"https://github.com/jquery/jquery",
}

// CommonDocsSites 是常见的静态文档站点。
var CommonDocsSites = []string{
	"https://docs.nestjs.com/",
	"https://go.dev/doc/",
	"https://clickhouse.com/docs",
}

// FailingDocsSites 是需要浏览器的文档站点。
var FailingDocsSites = []string{
	"https://www.tensorflow.org/api_docs",
	"https://docs.anthropic.com/en/docs",
	"https://www.rust-lang.org/learn",
}
