// 本文件实现带代理、重定向与请求日志脱敏的 fetch 封装。
//
// 来源：packages/fetch/src/fetch.ts
package fetch

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

var (
	sensitiveHeaderPattern     = regexp.MustCompile(`(?i)authorization|cookie|api[_-]?key|token|secret|password`)
	sensitiveQueryPattern      = regexp.MustCompile(`(?i)^(?:api[_-]?key|key|token|access_token|secret)$`)
	redirectContentHeaderPatt  = regexp.MustCompile(`(?i)^content-(?:length|type|encoding|language|location)$`)
	sensitiveRedirectHeaderPat = regexp.MustCompile(`(?i)^(?:(?:proxy-)?authorization|(?:www-)?authenticate|cookie2?)$|(?:^|[-_])(?:api[-_]?key|auth(?:orization|entication)?|token|secret|password)(?:$|[-_])`)
	urlQueryFallbackPattern    = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|key|token|access_token|secret)=)[^&\s"'#]+`)
	bearerFallbackPattern      = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	bodyJSONSecretPattern      = regexp.MustCompile(`(?i)("(?:api[_-]?key|token|secret|password|authorization|key)"\s*:\s*")[^"]*(")`)
	bodyFormSecretPattern      = regexp.MustCompile(`(?i)((?:api[_-]?key|token|secret|password)=)[^&\s"']+`)
)

const defaultMaxRedirects = 20

var redirectStatuses = map[int]bool{301: true, 302: true, 303: true, 307: true, 308: true}

// RequestInit 对应 fetch 的 RequestInit（Go 简化版）。
type RequestInit struct {
	Method   string
	Headers  map[string]string
	Body     any // string | []byte | io.Reader
	Redirect string
	Follow   int
	Context  context.Context
}

// Response 包装 net/http.Response，并记录重定向次数与最终 URL。
type Response struct {
	*http.Response
	URL           string
	RedirectCount int
}

// Redirected 表示响应是否经过至少一次重定向。
func (r *Response) Redirected() bool { return r.RedirectCount > 0 }

// IsSameOriginURL 判断两个 URL 的 scheme、host 与有效端口是否一致。
func IsSameOriginURL(from, to *url.URL) bool {
	return normalizedOrigin(from) == normalizedOrigin(to)
}

func normalizedOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return scheme + "://" + host + ":" + port
}

// ResolveRedirectURL 基于当前请求 URL 解析并校验重定向目标（仅允许无内嵌凭据的 http/https）。
func ResolveRedirectURL(location string, baseURL *url.URL) (*url.URL, error) {
	ref, err := url.Parse(location)
	if err != nil {
		return nil, fmt.Errorf("Invalid redirect URL: %s", location)
	}
	target := baseURL.ResolveReference(ref)
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("Unsupported redirect URL protocol: %s:", target.Scheme)
	}
	if target.User != nil {
		return nil, fmt.Errorf("Redirect URL must not contain embedded credentials")
	}
	return target, nil
}

// PrepareRedirectHeaders 构造重定向后的请求头：始终丢弃 Host，跨源时丢弃敏感头。
func PrepareRedirectHeaders(headers map[string]string, sameOrigin bool) map[string]string {
	next := map[string]string{}
	for name, value := range headers {
		if strings.EqualFold(name, "host") {
			continue
		}
		if !sameOrigin && sensitiveRedirectHeaderPat.MatchString(name) {
			continue
		}
		next[name] = value
	}
	return next
}

func omitHeadersMatching(headers map[string]string, pattern *regexp.Regexp) map[string]string {
	next := map[string]string{}
	for name, value := range headers {
		if !pattern.MatchString(name) {
			next[name] = value
		}
	}
	return next
}

func shouldChangeRedirectMethod(status int, method string) bool {
	upperMethod := strings.ToUpper(method)
	return (status == 303 && upperMethod != "GET" && upperMethod != "HEAD") ||
		((status == 301 || status == 302) && upperMethod == "POST")
}

// MaskSensitiveHeaders 把敏感请求头的值替换为 [REDACTED]。
func MaskSensitiveHeaders(headers map[string]string) map[string]string {
	masked := map[string]string{}
	for key, value := range headers {
		if sensitiveHeaderPattern.MatchString(key) {
			masked[key] = "[REDACTED]"
		} else {
			masked[key] = value
		}
	}
	return masked
}

// MaskSensitiveURL 隐藏 URL 查询参数中的凭据以及 Bearer/Basic token。
func MaskSensitiveURL(raw string) string {
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" {
		query := parsed.Query()
		for key := range query {
			if sensitiveQueryPattern.MatchString(key) {
				query.Set(key, "[REDACTED]")
			}
		}
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	out := urlQueryFallbackPattern.ReplaceAllString(raw, "$1[REDACTED]")
	out = bearerFallbackPattern.ReplaceAllString(out, "$1 [REDACTED]")
	return out
}

// MaskSensitiveBody 隐藏请求体里的凭据字段与键值。
func MaskSensitiveBody(body any) string {
	var text string
	if body != nil {
		text = fmt.Sprint(body)
	}
	out := bodyJSONSecretPattern.ReplaceAllString(text, "$1[REDACTED]$2")
	out = bodyFormSecretPattern.ReplaceAllString(out, "$1[REDACTED]")
	return out
}

func logRequest(method string, u *url.URL, headers map[string]string, body any, proxy *string, shouldBypass bool) {
	safeHeaders := MaskSensitiveHeaders(headers)
	safeURL := MaskSensitiveURL(u.String())
	safeBody := body
	if body != nil {
		safeBody = MaskSensitiveBody(body)
	}

	fmt.Println("=== FETCH REQUEST ===")
	fmt.Printf("Method: %s\n", method)
	fmt.Printf("URL: %s\n", safeURL)
	fmt.Println("Headers:")
	for key, value := range safeHeaders {
		fmt.Printf("  -H '%s: %s'\n", key, value)
	}
	if proxy != nil && !shouldBypass {
		fmt.Printf("Proxy: %s\n", *proxy)
	}
	if safeBody != nil && fmt.Sprint(safeBody) != "" {
		fmt.Printf("Body: %v\n", safeBody)
	}

	curlCommand := fmt.Sprintf("curl -X %s", method)
	for key, value := range safeHeaders {
		curlCommand += fmt.Sprintf(" -H '%s: %s'", key, value)
	}
	if safeBody != nil && fmt.Sprint(safeBody) != "" {
		curlCommand += fmt.Sprintf(" -d '%v'", safeBody)
	}
	if proxy != nil && !shouldBypass {
		curlCommand += fmt.Sprintf(" --proxy '%s'", *proxy)
	}
	curlCommand += fmt.Sprintf(" '%s'", safeURL)
	fmt.Printf("Equivalent curl: %s\n", curlCommand)
	fmt.Println("=====================")
}

func logResponse(resp *Response) {
	fmt.Println("=== FETCH RESPONSE ===")
	fmt.Printf("Status: %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	fmt.Println("Response Headers:")
	for key, values := range resp.Header {
		for _, value := range values {
			if sensitiveHeaderPattern.MatchString(key) {
				value = "[REDACTED]"
			}
			fmt.Printf("  %s: %s\n", key, value)
		}
	}
	fmt.Println("======================")
}

func logError(err error) {
	fmt.Println("=== FETCH ERROR ===")
	fmt.Printf("Error: %s\n", MaskSensitiveURL(err.Error()))
	fmt.Println("===================")
}

func buildTLSConfig(opts *AgentOptions) (*tls.Config, error) {
	cfg := &tls.Config{}
	if opts.RejectUnauthorized != nil && !*opts.RejectUnauthorized {
		cfg.InsecureSkipVerify = true
	}
	if len(opts.CA) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		for _, cert := range opts.CA {
			pool.AppendCertsFromPEM([]byte(cert))
		}
		cfg.RootCAs = pool
	}
	if opts.Cert != "" && opts.Key != "" {
		cert, err := tls.X509KeyPair([]byte(opts.Cert), []byte(opts.Key))
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

func createTransport(u *url.URL, agentOptions *AgentOptions, requestOptions *config_types.RequestOptions) (*http.Transport, error) {
	tlsConfig, err := buildTLSConfig(agentOptions)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		TLSClientConfig: tlsConfig,
		Proxy: func(req *http.Request) (*url.URL, error) {
			proxy := GetProxy(req.URL.Scheme+":", requestOptions)
			if proxy == nil || ShouldBypassProxy(req.URL.Hostname(), requestOptions) {
				return nil, nil
			}
			return url.Parse(*proxy)
		},
	}
	return transport, nil
}

func bodyToReader(body any) (io.Reader, bool, error) {
	switch b := body.(type) {
	case nil:
		return nil, false, nil
	case string:
		return strings.NewReader(b), false, nil
	case []byte:
		return bytes.NewReader(b), false, nil
	case io.Reader:
		return b, true, nil
	default:
		return strings.NewReader(fmt.Sprint(b)), false, nil
	}
}

// FetchwithRequestOptions 发送 HTTP 请求，处理 extraBodyProperties、代理、重定向头剥离与脱敏日志。
func FetchwithRequestOptions(urlInput string, init *RequestInit, requestOptions *config_types.RequestOptions) (*Response, error) {
	targetURL, err := url.Parse(urlInput)
	if err != nil || targetURL.Scheme == "" || targetURL.Host == "" {
		return nil, fmt.Errorf("Invalid URL: %s", urlInput)
	}
	// localhost 统一替换成 127.0.0.1，避免 IPv6 解析差异
	if targetURL.Host == "localhost" {
		targetURL.Host = "127.0.0.1"
	}
	if strings.ToLower(targetURL.Hostname()) == "localhost" {
		port := targetURL.Port()
		if port != "" {
			targetURL.Host = "127.0.0.1:" + port
		} else {
			targetURL.Host = "127.0.0.1"
		}
	}

	if init == nil {
		init = &RequestInit{}
	}

	agentOptions, err := GetAgentOptions(requestOptions)
	if err != nil {
		return nil, err
	}

	headers := map[string]string{}
	for key, value := range init.Headers {
		headers[key] = value
	}
	if requestOptions != nil {
		for key, value := range requestOptions.Headers {
			headers[key] = value
		}
	}

	method := init.Method
	if method == "" {
		method = "GET"
	}
	redirectMode := init.Redirect
	if redirectMode == "" {
		redirectMode = "follow"
	}
	maxRedirects := init.Follow
	if maxRedirects == 0 {
		maxRedirects = defaultMaxRedirects
	}

	finalBody := init.Body
	if requestOptions != nil && len(requestOptions.ExtraBodyProperties) > 0 {
		if bodyStr, ok := init.Body.(string); ok {
			var parsed map[string]any
			if jsonErr := json.Unmarshal([]byte(bodyStr), &parsed); jsonErr == nil && parsed != nil {
				for k, v := range requestOptions.ExtraBodyProperties {
					parsed[k] = v
				}
				if marshaled, marshalErr := json.Marshal(parsed); marshalErr == nil {
					finalBody = string(marshaled)
				}
			} else {
				log.Printf("Unable to parse HTTP request body: %v", jsonErr)
			}
		}
	}

	ctx := init.Context
	if ctx == nil {
		ctx = context.Background()
	}

	initialTransport, err := createTransport(targetURL, agentOptions, requestOptions)
	if err != nil {
		return nil, err
	}
	proxy := GetProxy(targetURL.Scheme+":", requestOptions)
	shouldBypass := ShouldBypassProxy(targetURL.Hostname(), requestOptions)
	if os.Getenv("VERBOSE_FETCH") != "" {
		logRequest(method, targetURL, headers, finalBody, proxy, shouldBypass)
	}

	currentURL := targetURL
	currentHeaders := map[string]string{}
	for k, v := range headers {
		currentHeaders[k] = v
	}
	currentMethod := method
	currentBody := finalBody
	currentTransport := initialTransport
	redirectCount := 0

	var finalResp *Response
	for {
		reqCtx, cancel := context.WithTimeout(ctx, time.Duration(agentOptions.Timeout)*time.Millisecond)
		req, reqErr := buildRequest(reqCtx, currentMethod, currentURL, currentHeaders, currentBody)
		if reqErr != nil {
			cancel()
			return nil, reqErr
		}
		// 直接用 RoundTrip，避免 net/http 客户端自行解析 Location / 跟随重定向
		httpResp, doErr := currentTransport.RoundTrip(req)
		if doErr != nil {
			cancel()
		} else if httpResp == nil {
			cancel()
			return nil, fmt.Errorf("request returned no response")
		} else if httpResp.Body == nil {
			cancel()
			httpResp.Body = http.NoBody
		} else {
			httpResp.Body = &cancelReadCloser{ReadCloser: httpResp.Body, cancel: cancel}
		}
		if doErr != nil {
			// 客户端取消返回 499，供 streamResponse 等上层识别
			if errorsIsAborted(doErr, ctx) {
				return &Response{
					Response: &http.Response{
						StatusCode: 499,
						Status:     "499 Client Closed Request",
						Header:     http.Header{},
					},
					URL:           currentURL.String(),
					RedirectCount: redirectCount,
				}, nil
			}
			if os.Getenv("VERBOSE_FETCH") != "" {
				logError(doErr)
			}
			return nil, doErr
		}

		if redirectMode == "error" && redirectStatuses[httpResp.StatusCode] {
			httpResp.Body.Close()
			return nil, fmt.Errorf("uri requested responds with a redirect, redirect mode is set to error: %s", currentURL.String())
		}

		if redirectMode != "follow" || !redirectStatuses[httpResp.StatusCode] {
			finalResp = &Response{Response: httpResp, URL: currentURL.String(), RedirectCount: redirectCount}
			break
		}

		location := httpResp.Header.Get("Location")
		if location == "" {
			finalResp = &Response{Response: httpResp, URL: currentURL.String(), RedirectCount: redirectCount}
			break
		}

		if redirectCount >= maxRedirects {
			httpResp.Body.Close()
			return nil, fmt.Errorf("Maximum redirect reached at: %s", currentURL.String())
		}

		nextURL, resolveErr := ResolveRedirectURL(location, currentURL)
		if resolveErr != nil {
			httpResp.Body.Close()
			return nil, resolveErr
		}

		sameOrigin := IsSameOriginURL(currentURL, nextURL)
		changesMethod := shouldChangeRedirectMethod(httpResp.StatusCode, currentMethod)

		_, isStream, _ := bodyToReader(currentBody)
		if !changesMethod && currentBody != nil && isStream {
			httpResp.Body.Close()
			return nil, fmt.Errorf("Cannot follow redirect with a stream request body")
		}

		nextHeaders := PrepareRedirectHeaders(currentHeaders, sameOrigin)
		nextMethod := currentMethod
		nextBody := currentBody
		if changesMethod {
			nextMethod = "GET"
			nextBody = nil
			nextHeaders = omitHeadersMatching(nextHeaders, redirectContentHeaderPatt)
		}

		// 清理重定向响应体，避免连接泄漏
		io.Copy(io.Discard, io.LimitReader(httpResp.Body, 64*1024))
		httpResp.Body.Close()

		if !sameOrigin {
			nextTransport, transportErr := createTransport(nextURL, agentOptions, requestOptions)
			if transportErr != nil {
				return nil, transportErr
			}
			currentTransport = nextTransport
		}

		redirectCount++
		currentURL = nextURL
		currentHeaders = nextHeaders
		currentMethod = nextMethod
		currentBody = nextBody
	}

	if os.Getenv("VERBOSE_FETCH") != "" {
		logResponse(finalResp)
	}
	if finalResp.StatusCode < 200 || finalResp.StatusCode >= 300 {
		if requestID := finalResp.Header.Get("x-request-id"); requestID != "" {
			fmt.Printf("Request ID: %s, Status: %d\n", requestID, finalResp.StatusCode)
		}
	}
	return finalResp, nil
}

// cancelReadCloser 在响应体关闭时释放请求上下文，避免读 body 期间超时被提前取消。
type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func errorsIsAborted(err error, ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "context canceled") || strings.Contains(msg, "abort")
}

func buildRequest(ctx context.Context, method string, u *url.URL, headers map[string]string, body any) (*http.Request, error) {
	reader, _, err := bodyToReader(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		if strings.EqualFold(key, "host") {
			req.Host = value
			continue
		}
		req.Header.Set(key, value)
	}
	return req, nil
}

// PatchedFetch 是 Go 版底层请求入口（对应 TS 的 node-fetch-patch 默认导出）：
// 仅负责发起一次请求，不跟随重定向、不做请求选项合并。
func PatchedFetch(rawURL string, init *RequestInit) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	method := "GET"
	headers := map[string]string{}
	var body any
	redirect := "manual"
	if init != nil {
		if init.Context != nil {
			ctx = init.Context
		}
		if init.Method != "" {
			method = init.Method
		}
		headers = init.Headers
		body = init.Body
		if init.Redirect == "follow" {
			redirect = "follow"
		}
	}
	reader, _, err := bodyToReader(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	client := &http.Client{}
	if redirect == "manual" {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client.Do(req)
}
