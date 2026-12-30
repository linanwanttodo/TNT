// Fetch 工具的 URL 守卫：拒绝非 HTTP 协议与云元数据地址（link-local），
// 并自己跟随重定向，避免 30x 跳到元数据地址绕过初始 URL 的检查。
//
// loopback 与私有网段刻意放行：CLI 跑在用户自己的机器上，读本地 dev server 或内网
// wiki 是常规工作。边界写在这里而不是每次都解析 DNS，因为每次抓取做一次 DNS 往返
// 只为覆盖一个窄场景并不划算，这段注释就是对覆盖范围的诚实描述。
//
// 来源：core/tools/fetchUrlGuard.ts
package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	ipv4HostPattern      = regexp.MustCompile(`^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$`)
	linkLocalV6HostRegex = regexp.MustCompile(`^fe[89ab][0-9a-f]:`)
)

// FetchRequestInit 是 fetch 初始化参数中守卫用到的部分。
type FetchRequestInit struct {
	Method  string
	Headers http.Header
	Body    []byte
}

// FetchFunc 是可注入的 fetch 形态（对应 TS 的 typeof fetch）。
type FetchFunc func(ctx context.Context, target string, init *FetchRequestInit) (*http.Response, error)

// URLRefusal 返回拒绝原因；空串表示允许抓取（对应 TS 返回 undefined）。
func URLRefusal(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return fmt.Sprintf("Fetch needs an absolute URL; %q is not one.", raw)
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Sprintf("Fetch reads http and https URLs only; %q is %s.", raw, parsed.Scheme)
	}

	host := strings.ToLower(parsed.Hostname())
	if isMetadataHost(host) {
		display := host
		if strings.Contains(host, ":") {
			display = "[" + host + "]"
		}
		return fmt.Sprintf("Fetch will not read %s: cloud metadata addresses answer on the link-local range and are not documentation.", display)
	}

	return ""
}

func isMetadataHost(host string) bool {
	if host == "metadata.google.internal" || host == "metadata" || host == "instance-data" {
		return true
	}
	if host == "0.0.0.0" || host == "::" || host == "[::]" {
		return true
	}
	if v4 := ipv4HostPattern.FindStringSubmatch(host); v4 != nil {
		// 169.254.0.0/16：元数据服务所在的网段。
		return v4[1] == "169" && v4[2] == "254"
	}
	// fe80::/10 的各种写法。
	return linkLocalV6HostRegex.MatchString(host)
}

// DefaultFetch 用标准库 http 客户端实现抓取；重定向交给守卫逐跳处理。
func DefaultFetch(ctx context.Context, target string, init *FetchRequestInit) (*http.Response, error) {
	method := http.MethodGet
	var body io.Reader
	var headers http.Header
	if init != nil {
		if init.Method != "" {
			method = init.Method
		}
		if len(init.Body) > 0 {
			body = bytes.NewReader(init.Body)
		}
		headers = init.Headers
	}
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	for key, values := range headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client.Do(request)
}

// CreateGuardedFetch 包一层抓取函数：每个 URL（含重定向目标）都先过 URLRefusal，
// 自己跟随重定向，跨 origin 时剥掉凭据头。
func CreateGuardedFetch(inner FetchFunc) FetchFunc {
	const maxRedirects = 5
	if inner == nil {
		inner = DefaultFetch
	}
	return func(ctx context.Context, rawTarget string, init *FetchRequestInit) (*http.Response, error) {
		target := rawTarget
		requestInit := cloneFetchInit(init)
		for hop := 0; hop <= maxRedirects; hop++ {
			if refusal := URLRefusal(target); refusal != "" {
				return nil, errors.New(refusal)
			}
			response, err := inner(ctx, target, requestInit)
			if err != nil {
				return nil, err
			}
			if isRedirectStatus(response.StatusCode) {
				location := response.Header.Get("Location")
				if location == "" {
					return response, nil
				}
				if response.Body != nil {
					_, _ = io.Copy(io.Discard, response.Body)
					_ = response.Body.Close()
				}
				next, resolved := resolveRedirect(location, target)
				if !resolved {
					return response, nil
				}
				if originOf(next) != originOf(target) {
					headers := cloneHeader(requestInit.Headers)
					deleteHeaderCaseInsensitive(headers, "authorization")
					deleteHeaderCaseInsensitive(headers, "proxy-authorization")
					deleteHeaderCaseInsensitive(headers, "cookie")
					requestInit = &FetchRequestInit{Method: requestInit.Method, Headers: headers, Body: requestInit.Body}
				}
				target = next
				continue
			}
			return response, nil
		}
		return nil, errors.New("Fetch refused: too many redirects")
	}
}

func isRedirectStatus(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func cloneFetchInit(init *FetchRequestInit) *FetchRequestInit {
	if init == nil {
		return &FetchRequestInit{}
	}
	return &FetchRequestInit{
		Method:  init.Method,
		Headers: cloneHeader(init.Headers),
		Body:    init.Body,
	}
}

func cloneHeader(header http.Header) http.Header {
	cloned := http.Header{}
	for key, values := range header {
		copied := make([]string, len(values))
		copy(copied, values)
		cloned[key] = copied
	}
	return cloned
}

func deleteHeaderCaseInsensitive(header http.Header, name string) {
	for key := range header {
		if strings.EqualFold(key, name) {
			delete(header, key)
		}
	}
}

// resolveRedirect 把 location 相对当前 target 解析为绝对 URL。
func resolveRedirect(location, target string) (string, bool) {
	base, err := url.Parse(target)
	if err != nil {
		return "", false
	}
	reference, err := url.Parse(location)
	if err != nil {
		return "", false
	}
	return base.ResolveReference(reference).String(), true
}

// originOf 返回 scheme://host（含端口）；解析失败返回空串。
func originOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
}
