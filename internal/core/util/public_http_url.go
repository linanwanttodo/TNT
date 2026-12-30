// 服务端 URL 抓取守卫：只允许 http/https，且主机必须解析到非私网地址；
// 重定向逐跳重新校验，避免公网 URL 被跳进内网。
//
// 来源：core/util/publicHttpUrl.ts
package util

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const maxRedirectHops = 5

// PublicURLOptions 是公网 URL 校验选项。
type PublicURLOptions struct {
	// AllowedHosts 是显式信任的主机；命中后跳过私网段检查（协议检查仍然执行）。
	AllowedHosts []string
	// ResolveWithProxy 表示请求经代理转发，由代理解析目标主机。
	ResolveWithProxy bool
}

// GuardedFetch 是公网 URL 守卫包装的抓取函数。init 可能为 nil。
type GuardedFetch func(ctx context.Context, target *url.URL, init *HTTPRequestInit) (*http.Response, error)

// HTTPRequestInit 是跨重定向转发的请求参数（对应 fetch 的 RequestInit 与 PublicUrlOptions）。
type HTTPRequestInit struct {
	Method           string
	Header           http.Header
	Body             io.Reader
	AllowedHosts     []string
	ResolveWithProxy bool
}

// lookupHostIPs 是 DNS 查询的测试缝。
var lookupHostIPs = func(host string) ([]net.IP, error) {
	return net.LookupIP(host)
}

// AssertPublicHTTPURL 校验 URL：协议必须是 http/https，主机必须解析到公网地址。
// 无法解析的主机按失败关闭处理。
func AssertPublicHTTPURL(input string, opts PublicURLOptions) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(input))
	if err != nil || parsed.Scheme == "" {
		return nil, fmt.Errorf("Invalid URL: %s", input)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("Blocked non-HTTP(S) URL: %s", parsed.Scheme)
	}

	host := strings.ToLower(parsed.Hostname())
	allowed := false
	for _, candidate := range opts.AllowedHosts {
		if strings.ToLower(candidate) == host {
			allowed = true
			break
		}
	}
	if allowed && !opts.ResolveWithProxy {
		return parsed, nil
	}

	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("Blocked internal host: %s", host)
	}

	if net.ParseIP(host) != nil {
		if isPrivateAddress(host) {
			return nil, fmt.Errorf("Blocked private or reserved address: %s", host)
		}
		return parsed, nil
	}

	resolved, err := lookupHostIPs(host)
	if err != nil {
		return nil, fmt.Errorf("Blocked host resolving to a private or reserved address: %s (%v)", host, err)
	}
	if allowed && opts.ResolveWithProxy && proxyHandlesHost(parsed) && len(resolved) > 0 {
		allSynthetic := true
		for _, ip := range resolved {
			if !isSyntheticProxyAddress(ip) {
				allSynthetic = false
				break
			}
		}
		if allSynthetic {
			return parsed, nil
		}
	}
	if len(resolved) == 0 {
		return nil, fmt.Errorf("Blocked host resolving to a private or reserved address: %s", host)
	}
	for _, ip := range resolved {
		if isPrivateAddress(ip.String()) {
			return nil, fmt.Errorf("Blocked host resolving to a private or reserved address: %s", host)
		}
	}
	return parsed, nil
}

// AssertConfiguredHTTPURL 校验运维显式配置的 URL：协议照常校验，主机视为受信任。
func AssertConfiguredHTTPURL(input string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(input))
	if err != nil || parsed.Scheme == "" {
		return nil, fmt.Errorf("Invalid URL: %s", input)
	}
	host := strings.ToLower(parsed.Hostname())
	return AssertPublicHTTPURL(input, PublicURLOptions{AllowedHosts: []string{host}})
}

// FetchConfiguredURL 校验显式配置的 URL 后抓取一次。
func FetchConfiguredURL(ctx context.Context, input string, init *HTTPRequestInit, fetchFn GuardedFetch) (*http.Response, error) {
	parsed, err := AssertConfiguredHTTPURL(input)
	if err != nil {
		return nil, err
	}
	if fetchFn == nil {
		fetchFn = defaultGuardedFetch
	}
	return fetchFn(ctx, parsed, init)
}

// FetchPublicURL 抓取公网 URL，并手动跟随重定向，逐跳重新校验地址；
// 跨源跳转时移除敏感请求头。
func FetchPublicURL(ctx context.Context, input string, init *HTTPRequestInit, fetchFn GuardedFetch) (*http.Response, error) {
	if init == nil {
		init = &HTTPRequestInit{}
	}
	current, err := AssertPublicHTTPURL(input, PublicURLOptions{
		AllowedHosts:     init.AllowedHosts,
		ResolveWithProxy: init.ResolveWithProxy,
	})
	if err != nil {
		return nil, err
	}
	forwarded := &HTTPRequestInit{
		Method: init.Method,
		Header: init.Header.Clone(),
		Body:   init.Body,
	}
	if fetchFn == nil {
		fetchFn = defaultGuardedFetch
	}
	response, err := fetchFn(ctx, current, forwarded)
	if err != nil {
		return nil, err
	}
	previousOrigin := originOf(current)
	for hop := 0; ; hop++ {
		location := response.Header.Get("Location")
		if response.StatusCode < 300 || response.StatusCode >= 400 || location == "" {
			return response, nil
		}
		if hop >= maxRedirectHops {
			return nil, fmt.Errorf("Redirect chain exceeded %d hops", maxRedirectHops)
		}
		if response.Body != nil {
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
		}
		base := response.Request.URL
		if base == nil || response.Request.URL.String() == "" {
			base = current
		}
		locationURL, err := url.Parse(location)
		if err != nil {
			return nil, fmt.Errorf("Invalid URL: %s", location)
		}
		next := base.ResolveReference(locationURL)
		validatedNext, err := AssertPublicHTTPURL(next.String(), PublicURLOptions{
			AllowedHosts:     init.AllowedHosts,
			ResolveWithProxy: init.ResolveWithProxy,
		})
		if err != nil {
			return nil, err
		}
		nextInit := forwarded
		if originOf(validatedNext) != previousOrigin {
			headers := forwarded.Header.Clone()
			if headers == nil {
				headers = http.Header{}
			}
			headers.Del("Authorization")
			headers.Del("Proxy-Authorization")
			headers.Del("Cookie")
			nextInit = &HTTPRequestInit{Method: forwarded.Method, Header: headers, Body: forwarded.Body}
		}
		response, err = fetchFn(ctx, validatedNext, nextInit)
		if err != nil {
			return nil, err
		}
		previousOrigin = originOf(validatedNext)
	}
}

func isSyntheticProxyAddress(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return ipv4InCIDR(v4, [4]byte{198, 18, 0, 0}, 15)
	}
	if v6 := ip.To16(); v6 != nil {
		return ipv6InCIDR(v6, 48, 0x2001, 0x0002, 0, 0)
	}
	return false
}

func ipv4InCIDR(ip net.IP, cidr [4]byte, prefix int) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	full := prefix / 8
	for i := 0; i < full; i++ {
		if ip4[i] != cidr[i] {
			return false
		}
	}
	rest := prefix % 8
	if rest == 0 {
		return true
	}
	mask := byte(0xff << (8 - rest))
	return ip4[full]&mask == cidr[full]&mask
}

func ipv6InCIDR(ip net.IP, prefix int, cidr ...uint16) bool {
	ip16 := ip.To16()
	if ip16 == nil {
		return false
	}
	groups := make([]uint16, 8)
	for i := 0; i < 8; i++ {
		groups[i] = uint16(ip16[i*2])<<8 | uint16(ip16[i*2+1])
	}
	full := prefix / 16
	for i := 0; i < full; i++ {
		if groups[i] != cidr[i] {
			return false
		}
	}
	rest := prefix % 16
	if rest == 0 {
		return true
	}
	mask := uint16(0xffff << (16 - rest))
	return groups[full]&mask == cidr[full]&mask
}

var privateIPv4Ranges = []struct {
	cidr   [4]byte
	prefix int
}{
	{[4]byte{0, 0, 0, 0}, 8},
	{[4]byte{10, 0, 0, 0}, 8},
	{[4]byte{100, 64, 0, 0}, 10},
	{[4]byte{127, 0, 0, 0}, 8},
	{[4]byte{169, 254, 0, 0}, 16},
	{[4]byte{172, 16, 0, 0}, 12},
	{[4]byte{192, 0, 0, 0}, 24},
	{[4]byte{192, 168, 0, 0}, 16},
	{[4]byte{198, 18, 0, 0}, 15},
	{[4]byte{224, 0, 0, 0}, 4},
	{[4]byte{240, 0, 0, 0}, 4},
}

var privateIPv6Ranges = []struct {
	cidr   [8]uint16
	prefix int
}{
	{[8]uint16{0, 0, 0, 0, 0, 0, 0, 0}, 128},
	{[8]uint16{0, 0, 0, 0, 0, 0, 0, 1}, 128},
	{[8]uint16{0, 0, 0, 0, 0, 0, 0, 0}, 8},
	{[8]uint16{0xfe80, 0, 0, 0, 0, 0, 0, 0}, 10},
	{[8]uint16{0xfc00, 0, 0, 0, 0, 0, 0, 0}, 7},
	{[8]uint16{0xff00, 0, 0, 0, 0, 0, 0, 0}, 8},
	{[8]uint16{0x2001, 0x0db8, 0, 0, 0, 0, 0, 0}, 32},
}

func isPrivateAddress(address string) bool {
	ip := net.ParseIP(address)
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		for _, r := range privateIPv4Ranges {
			if ipv4InCIDR(v4, r.cidr, r.prefix) {
				return true
			}
		}
		return false
	}
	for _, r := range privateIPv6Ranges {
		if ipv6InCIDR(ip, r.prefix, r.cidr[:]...) {
			return true
		}
	}
	return false
}

func proxyHandlesHost(target *url.URL) bool {
	enabled := os.Getenv("NODE_USE_ENV_PROXY") == "1"
	if !enabled {
		for _, arg := range os.Args {
			if arg == "--use-env-proxy" {
				enabled = true
				break
			}
		}
	}
	if !enabled {
		return false
	}
	proxy := ""
	if target.Scheme == "https" {
		proxy = os.Getenv("HTTPS_PROXY")
		if proxy == "" {
			proxy = os.Getenv("https_proxy")
		}
	} else {
		proxy = os.Getenv("HTTP_PROXY")
		if proxy == "" {
			proxy = os.Getenv("http_proxy")
		}
	}
	if proxy == "" {
		return false
	}
	host := strings.ToLower(target.Hostname())
	noProxyRaw := os.Getenv("NO_PROXY")
	if noProxyRaw == "" {
		noProxyRaw = os.Getenv("no_proxy")
	}
	for _, entry := range strings.Split(noProxyRaw, ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if entry == "*" {
			return false
		}
		normalized := strings.TrimPrefix(entry, ".")
		if host == normalized || strings.HasSuffix(host, "."+normalized) {
			return false
		}
	}
	return true
}

func originOf(target *url.URL) string {
	return target.Scheme + "://" + target.Host
}

func defaultGuardedFetch(ctx context.Context, target *url.URL, init *HTTPRequestInit) (*http.Response, error) {
	method := http.MethodGet
	var body io.Reader
	var headers http.Header
	if init != nil {
		if init.Method != "" {
			method = init.Method
		}
		body = init.Body
		headers = init.Header
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client.Do(req)
}
