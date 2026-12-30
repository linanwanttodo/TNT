// 抓取网站 favicon：读取首页 HTML 的 <link rel="...icon...">，再下载图标为 base64 data URL。
//
// 来源：core/util/fetchFavicon.ts
package util

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// FaviconFetchFunc 是可注入的 HTTP 抓取函数；nil 时使用 DefaultFaviconFetch。
type FaviconFetchFunc func(ctx context.Context, rawURL string) (*http.Response, error)

// DefaultFaviconFetch 用标准库 http 客户端发起 GET。
func DefaultFaviconFetch(ctx context.Context, rawURL string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(request)
}

var (
	linkTagPattern  = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	relAttrPattern  = regexp.MustCompile(`(?i)\brel\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	hrefAttrPattern = regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

func attrValue(match []string) string {
	for i := 1; i < len(match); i++ {
		if match[i] != "" {
			return match[i]
		}
	}
	return ""
}

// findFaviconHref 从 HTML 里找第一个 rel 含 icon 且带 href 的 link 标签。
func findFaviconHref(html string) string {
	for _, tag := range linkTagPattern.FindAllString(html, -1) {
		relMatch := relAttrPattern.FindStringSubmatch(tag)
		if relMatch == nil || !strings.Contains(strings.ToLower(attrValue(relMatch)), "icon") {
			continue
		}
		hrefMatch := hrefAttrPattern.FindStringSubmatch(tag)
		if hrefMatch == nil {
			continue
		}
		if href := attrValue(hrefMatch); href != "" {
			return href
		}
	}
	return ""
}

// FindFaviconPath 从首页 HTML 里找 favicon 链接并解析为绝对 URL；找不到返回 nil。
func FindFaviconPath(ctx context.Context, pageURL *url.URL, fetchFn FaviconFetchFunc) *string {
	if fetchFn == nil {
		fetchFn = DefaultFaviconFetch
	}
	baseURL := fmt.Sprintf("%s://%s", pageURL.Scheme, pageURL.Hostname())

	response, err := fetchFn(ctx, baseURL)
	if err != nil {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon for %s: %v", baseURL, err))
	} else {
		found := fetchFaviconHref(response, baseURL)
		if found != "" {
			return &found
		}
	}
	Logger.Debug(fmt.Sprintf("Failed to find favicon for %s", baseURL))
	return nil
}

// fetchFaviconHref 读取首页响应体并解析 favicon 的绝对地址；任何失败都返回空串。
func fetchFaviconHref(response *http.Response, baseURL string) string {
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon for %s: HTTP error! status: %d", baseURL, response.StatusCode))
		return ""
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon for %s: %v", baseURL, err))
		return ""
	}
	href := findFaviconHref(string(body))
	if href == "" {
		return ""
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	resolved, err := base.Parse(href)
	if err != nil {
		return ""
	}
	return resolved.String()
}

// GetFaviconBase64 下载 favicon 并编码为 data URL；失败返回 nil。
func GetFaviconBase64(ctx context.Context, faviconURL string, fetchFn FaviconFetchFunc) *string {
	if fetchFn == nil {
		fetchFn = DefaultFaviconFetch
	}
	response, err := fetchFn(ctx, faviconURL)
	if err != nil {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon from %s: %v", faviconURL, err))
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon from %s: HTTP error! status: %d", faviconURL, response.StatusCode))
		return nil
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		Logger.Debug(fmt.Sprintf("Failed to fetch favicon from %s: %v", faviconURL, err))
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	mimeType := response.Header.Get("content-type")
	if mimeType == "" {
		mimeType = "image/x-icon"
	}
	result := fmt.Sprintf("data:%s;base64,%s", mimeType, encoded)
	return &result
}

// FetchFavicon 组合查找并下载 favicon；找不到或失败返回 nil。
func FetchFavicon(ctx context.Context, pageURL *url.URL, fetchFn FaviconFetchFunc) *string {
	faviconPath := FindFaviconPath(ctx, pageURL, fetchFn)
	if faviconPath == nil {
		return nil
	}
	return GetFaviconBase64(ctx, *faviconPath, fetchFn)
}
