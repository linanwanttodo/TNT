// 静态站点抓取器：按路径广度优先抓取同站页面并提取链接。
// 来源：core/indexing/docs/crawlers/CheerioCrawler.ts
package crawlers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// CheerioCrawler 抓取静态站点页面。
type CheerioCrawler struct {
	startURL            *url.URL
	maxRequestsPerCrawl int
	maxDepth            int
}

var ignorePathsEndingIn = []string{
	"favicon.ico",
	"robots.txt",
	".rst.txt",
	"genindex",
	"py-modindex",
	"search.html",
	"search",
	"genindex.html",
	"changelog",
	"changelog.html",
}

// NewCheerioCrawler 创建静态站点抓取器。
func NewCheerioCrawler(startURL *url.URL, maxRequestsPerCrawl, maxDepth int) *CheerioCrawler {
	return &CheerioCrawler{startURL: startURL, maxRequestsPerCrawl: maxRequestsPerCrawl, maxDepth: maxDepth}
}

type crawlPath struct {
	path  string
	depth int
}

// Crawl 从起始 URL 开始抓取。
func (c *CheerioCrawler) Crawl(ctx context.Context) ([]PageData, error) {
	currentPageCount := 0
	fmt.Printf("[CheerioCrawler] Starting crawl from: %s - Max Depth: %d\n", c.startURL.String(), c.maxDepth)

	baseURL, basePath := splitURL(c.startURL)
	paths := []crawlPath{{path: basePath, depth: 0}}
	pages := []PageData{}
	index := 0

	for index < len(paths) {
		end := index + 50
		if end > len(paths) {
			end = len(paths)
		}
		batch := paths[index:end]

		for _, item := range batch {
			htmlContent, links := c.getLinksFromURL(ctx, baseURL, item.path)
			if htmlContent != "" && item.depth <= c.maxDepth {
				pages = append(pages, PageData{URL: c.startURL.String(), Path: item.path, Content: htmlContent})
				currentPageCount++
				if currentPageCount >= c.maxRequestsPerCrawl {
					fmt.Println("Crawl completed - max requests reached")
					return pages, nil
				}
			}
			if item.depth < c.maxDepth {
				for _, link := range links {
					exists := false
					for _, p := range paths {
						if p.path == link {
							exists = true
							break
						}
					}
					if !exists {
						paths = append(paths, crawlPath{path: link, depth: item.depth + 1})
					}
				}
			}
		}
		index += len(batch)
	}

	fmt.Println("Crawl completed")
	return pages, nil
}

func splitURL(startURL *url.URL) (baseURL string, basePath string) {
	root := *startURL
	root.Path = "/"
	root.RawQuery = ""
	root.Fragment = ""
	return root.String(), startURL.Path
}

func (c *CheerioCrawler) getLinksFromURL(ctx context.Context, rawURL, path string) (string, []string) {
	baseParsed, err := url.Parse(rawURL)
	if err != nil {
		return "", nil
	}
	location, err := baseParsed.Parse(path)
	if err != nil {
		return "", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return "", nil
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "maximum redirect") {
			fmt.Printf("[CheerioCrawler] Maximum redirect reached for: %s\n", location.String())
			return "", nil
		}
		fmt.Println(err)
		return "", nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", nil
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", nil
	}
	htmlContent := string(body)

	if strings.Contains(rawURL, "github.com") {
		return htmlContent, nil
	}

	links := extractLinks(htmlContent, location, baseParsed.Hostname())
	deduped := []string{}
	seen := map[string]bool{}
	for _, link := range links {
		if seen[link] || strings.Contains(link, "#") {
			continue
		}
		ignored := false
		for _, ending := range ignorePathsEndingIn {
			if strings.HasSuffix(link, ending) {
				ignored = true
				break
			}
		}
		if ignored {
			continue
		}
		seen[link] = true
		deduped = append(deduped, link)
	}
	return htmlContent, deduped
}

func extractLinks(htmlContent string, location *url.URL, hostname string) []string {
	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return nil
	}
	links := []string{}
	var walk func(node *html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "a" {
			for _, attr := range node.Attr {
				if attr.Key != "href" {
					continue
				}
				if attr.Val == "" {
					break
				}
				parsed, err := location.Parse(attr.Val)
				if err != nil {
					break
				}
				if parsed.Hostname() == hostname {
					links = append(links, parsed.Path)
				}
				break
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return links
}
