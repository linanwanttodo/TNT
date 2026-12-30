// 文件说明：TNT IDE API 的 OpenAPI 生成运行时（配置、请求构造、中间件链、
// 查询串序列化与 JSON/文本响应包装），是 TS runtime.ts 的 Go 等价实现。
// 来源：packages/sdk/typescript/api/src/runtime.ts
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BasePath 是未配置 basePath 时的默认 API 根地址（TS 会对末尾斜杠做修剪，此处常量本就没有）。
const BasePath = "http://localhost:3001"

// FetchAPI 是底层 HTTP 发送函数的抽象，对应 TS 的 fetch 签名。
type FetchAPI func(ctx context.Context, url string, init *RequestInit) (*http.Response, error)

// HTTPMethod 是请求方法类型。
type HTTPMethod string

// HTTPHeaders 是请求头键值对。
type HTTPHeaders map[string]string

// HTTPQuery 是查询参数表；值可以是标量、切片或嵌套表。
type HTTPQuery map[string]any

// HTTPBody 是请求体允许的原始类型集合（表单、URL 编码参数或任意可 JSON 序列化的值）。
type HTTPBody = any

// RequestInit 对应 TS 的 RequestInit / HTTPRequestInit（Go 侧合并为同一结构）。
type RequestInit struct {
	Method      string
	Headers     HTTPHeaders
	Body        any
	Credentials string
}

// HTTPRequestInit 是 RequestInit 的别名，保留 TS 里的类型名。
type HTTPRequestInit = RequestInit

// FetchParams 是中间件可改写的请求参数。
type FetchParams struct {
	URL  string
	Init *RequestInit
}

// RequestOpts 是单次生成 API 调用的静态请求描述。
type RequestOpts struct {
	Path    string
	Method  HTTPMethod
	Headers HTTPHeaders
	Query   HTTPQuery
	Body    any
}

// InitOverrideContext 传给 InitOverrideFunc 的上下文，对应 TS 的 {init, context}。
type InitOverrideContext struct {
	Init    *HTTPRequestInit
	Context RequestOpts
}

// InitOverrideFunc 允许调用方在发送前改写请求初始化参数。
type InitOverrideFunc func(ctx context.Context, requestContext InitOverrideContext) (*RequestInit, error)

// InitOverrideFunction 是 InitOverrideFunc 的别名，保留 TS 里的类型名。
type InitOverrideFunction = InitOverrideFunc

// Json 是任意 JSON 值的别名（对应 TS 的 Json = any）。
type Json = any

// ModelPropertyNaming 是模型属性命名风格。
type ModelPropertyNaming string

const (
	ModelPropertyNamingCamelCase  ModelPropertyNaming = "camelCase"
	ModelPropertyNamingSnakeCase  ModelPropertyNaming = "snake_case"
	ModelPropertyNamingPascalCase ModelPropertyNaming = "PascalCase"
	ModelPropertyNamingOriginal   ModelPropertyNaming = "original"
)

// APIKeyProvider 返回 apiKey 安全方案的值；返回空串表示不附加该请求头。
type APIKeyProvider func(name string) (string, error)

// AccessTokenProvider 返回 OAuth2/accessToken 安全方案的值。
type AccessTokenProvider func(name string, scopes []string) (string, error)

// ConfigurationParameters 是 Configuration 的构造参数集合。
type ConfigurationParameters struct {
	BasePath             string
	FetchAPI             FetchAPI
	Middleware           []Middleware
	QueryParamsStringify func(HTTPQuery) string
	Username             string
	Password             string
	APIKey               APIKeyProvider
	AccessToken          AccessTokenProvider
	Headers              HTTPHeaders
	Credentials          string
}

// Configuration 包装配置参数并补齐默认值。
type Configuration struct {
	params ConfigurationParameters
}

// NewConfiguration 创建配置；零值参数使用默认 basePath 与查询串序列化函数。
func NewConfiguration(params ConfigurationParameters) *Configuration {
	return &Configuration{params: params}
}

// SetConfig 替换内部配置参数。
func (c *Configuration) SetConfig(params ConfigurationParameters) {
	c.params = params
}

// Configuration 返回底层参数（供需要读取完整配置的调用方使用）。
func (c *Configuration) ConfigurationParameters() ConfigurationParameters {
	return c.params
}

// BasePath 返回生效的 API 根地址。
func (c *Configuration) BasePath() string {
	if c.params.BasePath != "" {
		return c.params.BasePath
	}
	return BasePath
}

// FetchAPI 返回自定义的 HTTP 发送函数；nil 表示使用默认实现。
func (c *Configuration) FetchAPI() FetchAPI {
	return c.params.FetchAPI
}

// Middleware 返回配置的中间件列表。
func (c *Configuration) Middleware() []Middleware {
	return c.params.Middleware
}

// QueryParamsStringify 返回查询串序列化函数，未配置时使用 Querystring。
func (c *Configuration) QueryParamsStringify() func(HTTPQuery) string {
	if c.params.QueryParamsStringify != nil {
		return c.params.QueryParamsStringify
	}
	return Querystring
}

// Username 返回 basic 认证用户名。
func (c *Configuration) Username() string {
	return c.params.Username
}

// Password 返回 basic 认证密码。
func (c *Configuration) Password() string {
	return c.params.Password
}

// APIKey 返回 apiKey 取值函数；未配置时为 nil。
func (c *Configuration) APIKey() APIKeyProvider {
	return c.params.APIKey
}

// AccessToken 返回 accessToken 取值函数；未配置时为 nil。
func (c *Configuration) AccessToken() AccessTokenProvider {
	return c.params.AccessToken
}

// Headers 返回每次请求都会附带的请求头。
func (c *Configuration) Headers() HTTPHeaders {
	return c.params.Headers
}

// Credentials 返回凭据模式设置（浏览器 fetch 语义，Go 侧仅透传）。
func (c *Configuration) Credentials() string {
	return c.params.Credentials
}

// DefaultConfig 是未显式传配置时使用的默认配置。
var DefaultConfig = NewConfiguration(ConfigurationParameters{})

// Middleware 的三种可选挂钩，对应 TS 的 pre / post / onError。
type Middleware struct {
	Pre     func(ctx context.Context, c RequestContext) (*FetchParams, error)
	Post    func(ctx context.Context, c ResponseContext) (*http.Response, error)
	OnError func(ctx context.Context, c ErrorContext) (*http.Response, error)
}

// PreMiddleware 是 Middleware.Pre 的函数类型，供 WithPreMiddleware 使用。
type PreMiddleware = func(ctx context.Context, c RequestContext) (*FetchParams, error)

// PostMiddleware 是 Middleware.Post 的函数类型。

type PostMiddleware = func(ctx context.Context, c ResponseContext) (*http.Response, error)

// RequestContext 是 pre 中间件拿到的上下文。
type RequestContext struct {
	Fetch FetchAPI
	URL   string
	Init  *RequestInit
}

// ResponseContext 是 post 中间件拿到的上下文。
type ResponseContext struct {
	Fetch    FetchAPI
	URL      string
	Init     *RequestInit
	Response *http.Response
}

// ErrorContext 是 onError 中间件拿到的上下文。
type ErrorContext struct {
	Fetch    FetchAPI
	URL      string
	Init     *RequestInit
	Error    error
	Response *http.Response
}

var jsonRegex = regexp.MustCompile(`(?i)^(:?application/json|[^;/ \t]+/[^;/ \t]+[+]json)[ \t]*(:?;.*)?$`)

// BaseAPI 是所有生成 API 类的基类：负责拼 URL、套中间件、发请求并校验状态码。
type BaseAPI struct {
	configuration *Configuration
	middleware    []Middleware
}

// NewBaseAPI 创建基类实例；配置为 nil 时使用 DefaultConfig。
func NewBaseAPI(configuration *Configuration) *BaseAPI {
	if configuration == nil {
		configuration = DefaultConfig
	}
	return &BaseAPI{
		configuration: configuration,
		middleware:    configuration.Middleware(),
	}
}

// Configuration 返回该实例使用的配置。
func (b *BaseAPI) Configuration() *Configuration {
	return b.configuration
}

// WithMiddleware 复制一个实例并追加中间件（不修改原实例，对应 TS 的 clone 语义）。
func (b *BaseAPI) WithMiddleware(middlewares ...Middleware) *BaseAPI {
	next := &BaseAPI{
		configuration: b.configuration,
		middleware:    append([]Middleware(nil), b.middleware...),
	}
	next.middleware = append(next.middleware, middlewares...)
	return next
}

// WithPreMiddleware 把若干 pre 钩子包装成中间件后追加。
func (b *BaseAPI) WithPreMiddleware(preMiddlewares ...PreMiddleware) *BaseAPI {
	middlewares := make([]Middleware, 0, len(preMiddlewares))
	for _, pre := range preMiddlewares {
		middlewares = append(middlewares, Middleware{Pre: pre})
	}
	return b.WithMiddleware(middlewares...)
}

// WithPostMiddleware 把若干 post 钩子包装成中间件后追加。
func (b *BaseAPI) WithPostMiddleware(postMiddlewares ...PostMiddleware) *BaseAPI {
	middlewares := make([]Middleware, 0, len(postMiddlewares))
	for _, post := range postMiddlewares {
		middlewares = append(middlewares, Middleware{Post: post})
	}
	return b.WithMiddleware(middlewares...)
}

// IsJSONMime 判断 MIME 是否属于 JSON 类型（与 TS 的 jsonRegex 一致）。
func (b *BaseAPI) IsJSONMime(mime string) bool {
	if mime == "" {
		return false
	}
	return jsonRegex.MatchString(mime)
}

// Request 构造并发送请求；非 2xx 响应返回 ResponseError。
func (b *BaseAPI) Request(ctx context.Context, opts RequestOpts, initOverrides ...InitOverrideFunc) (*http.Response, error) {
	var override InitOverrideFunc
	if len(initOverrides) > 0 {
		override = initOverrides[0]
	}
	params, err := b.createFetchParams(ctx, opts, override)
	if err != nil {
		return nil, err
	}
	response, err := b.fetchApi(ctx, params.URL, params.Init)
	if err != nil {
		return nil, err
	}
	if response != nil && response.StatusCode >= 200 && response.StatusCode < 300 {
		return response, nil
	}
	return nil, &ResponseError{Response: response, Msg: "Response returned an error code"}
}

func (b *BaseAPI) createFetchParams(ctx context.Context, opts RequestOpts, initOverride InitOverrideFunc) (FetchParams, error) {
	u := b.configuration.BasePath() + opts.Path
	if len(opts.Query) != 0 {
		// 只有存在查询参数时才拼 "?"，避免出现以 "?" 结尾的 URL。
		u += "?" + b.configuration.QueryParamsStringify()(opts.Query)
	}

	headers := HTTPHeaders{}
	for k, v := range b.configuration.Headers() {
		headers[k] = v
	}
	for k, v := range opts.Headers {
		headers[k] = v
	}
	initParams := RequestInit{
		Method:      string(opts.Method),
		Headers:     headers,
		Body:        opts.Body,
		Credentials: b.configuration.Credentials(),
	}

	overridden := initParams
	if initOverride != nil {
		override, err := initOverride(ctx, InitOverrideContext{Init: &initParams, Context: opts})
		if err != nil {
			return FetchParams{}, err
		}
		if override != nil {
			if override.Method != "" {
				overridden.Method = override.Method
			}
			if override.Headers != nil {
				overridden.Headers = override.Headers
			}
			if override.Body != nil {
				overridden.Body = override.Body
			}
			if override.Credentials != "" {
				overridden.Credentials = override.Credentials
			}
		}
	}

	body := overridden.Body
	switch overridden.Body.(type) {
	case nil, string, []byte, io.Reader, url.Values:
		// 表单/字节/已序列化的请求体保持原样。
	default:
		if b.IsJSONMime(headers["Content-Type"]) {
			data, err := json.Marshal(overridden.Body)
			if err != nil {
				return FetchParams{}, err
			}
			body = data
		}
	}

	return FetchParams{
		URL: u,
		Init: &RequestInit{
			Method:      overridden.Method,
			Headers:     overridden.Headers,
			Body:        body,
			Credentials: overridden.Credentials,
		},
	}, nil
}

// fetchRaw 暴露带中间件的发送函数，供中间件上下文的 Fetch 字段回调使用。
func (b *BaseAPI) fetchRaw(ctx context.Context, u string, init *RequestInit) (*http.Response, error) {
	return b.fetchApi(ctx, u, init)
}

func (b *BaseAPI) fetchApi(ctx context.Context, u string, init *RequestInit) (*http.Response, error) {
	params := FetchParams{URL: u, Init: init}
	fetch := FetchAPI(b.fetchRaw)
	for _, mw := range b.middleware {
		if mw.Pre != nil {
			next, err := mw.Pre(ctx, RequestContext{Fetch: fetch, URL: params.URL, Init: params.Init})
			if err != nil {
				return nil, err
			}
			if next != nil {
				params = *next
			}
		}
	}
	doFetch := b.configuration.FetchAPI()
	if doFetch == nil {
		doFetch = defaultFetchAPI
	}
	response, err := doFetch(ctx, params.URL, params.Init)
	if err != nil {
		for _, mw := range b.middleware {
			if mw.OnError != nil {
				alt, err2 := mw.OnError(ctx, ErrorContext{
					Fetch:    fetch,
					URL:      params.URL,
					Init:     params.Init,
					Error:    err,
					Response: response,
				})
				if err2 != nil {
					return nil, err2
				}
				if alt != nil {
					response = alt
				}
			}
		}
		if response == nil {
			return nil, &FetchError{
				Cause: err,
				Msg:   "The request failed and the interceptors did not return an alternative response",
			}
		}
	}
	for _, mw := range b.middleware {
		if mw.Post != nil {
			next, err := mw.Post(ctx, ResponseContext{
				Fetch:    fetch,
				URL:      params.URL,
				Init:     params.Init,
				Response: response,
			})
			if err != nil {
				return nil, err
			}
			if next != nil {
				response = next
			}
		}
	}
	return response, nil
}

// defaultFetchAPI 是标准库实现的底层发送：把 Body 转成 reader 并补上请求头。
// shortcut: 不支持浏览器 fetch 的 credentials（cookie）语义，服务端/CLI 场景不需要。
func defaultFetchAPI(ctx context.Context, u string, init *RequestInit) (*http.Response, error) {
	var body io.Reader
	switch b := init.Body.(type) {
	case nil:
	case string:
		body = strings.NewReader(b)
	case []byte:
		body = bytes.NewReader(b)
	case io.Reader:
		body = b
	case url.Values:
		body = strings.NewReader(b.Encode())
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, init.Method, u, body)
	if err != nil {
		return nil, err
	}
	for k, v := range init.Headers {
		req.Header.Set(k, v)
	}
	return http.DefaultClient.Do(req)
}

// ResponseError 表示服务端返回了非 2xx 状态码。
type ResponseError struct {
	Response *http.Response
	Msg      string
}

func (e *ResponseError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "ResponseError"
}

// FetchError 表示请求失败且没有中间件提供替代响应。
type FetchError struct {
	Cause error
	Msg   string
}

func (e *FetchError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "FetchError"
}

func (e *FetchError) Unwrap() error {
	return e.Cause
}

// RequiredError 表示生成 API 方法的必填参数缺失。
type RequiredError struct {
	Field string
	Msg   string
}

func (e *RequiredError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "RequiredError"
}

// CollectionFormats 是 OpenAPI 集合参数的编码字符表。
var CollectionFormats = map[string]string{
	"csv":   ",",
	"ssv":   " ",
	"tsv":   "\t",
	"pipes": "|",
}

// Querystring 按 OpenAPI Generator 规则序列化查询参数。
func Querystring(params HTTPQuery) string {
	return querystringWithPrefix(params, "")
}

func querystringWithPrefix(params HTTPQuery, keyPrefix string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	// TS 依赖对象插入顺序；Go map 无序，排序保证输出稳定。
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		part := querystringSingleKey(key, params[key], keyPrefix)
		if len(part) > 0 {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "&")
}

func querystringSingleKey(key string, value any, keyPrefix string) string {
	fullKey := key
	if len(keyPrefix) > 0 {
		fullKey = keyPrefix + "[" + key + "]"
	}
	if value == nil {
		return EncodeURIComponent(fullKey) + "=" + EncodeURIComponent("null")
	}
	if t, ok := value.(time.Time); ok {
		return EncodeURIComponent(fullKey) + "=" + EncodeURIComponent(t.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		encodedKey := EncodeURIComponent(fullKey)
		items := make([]string, 0, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			items = append(items, EncodeURIComponent(jsString(rv.Index(i).Interface())))
		}
		return encodedKey + "=" + strings.Join(items, "&"+encodedKey+"=")
	}
	if m, ok := value.(map[string]any); ok {
		return querystringWithPrefix(HTTPQuery(m), fullKey)
	}
	return EncodeURIComponent(fullKey) + "=" + EncodeURIComponent(jsString(value))
}

// jsString 复刻 JS 的 String(value) 语义，保证查询串编码与 TS 一致。
func jsString(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	default:
		return fmt.Sprint(value)
	}
}

// EncodeURIComponent 复刻 JS 的 encodeURIComponent（不转义 A-Za-z0-9 - _ . ! ~ * ' ( )）。
func EncodeURIComponent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Exists 判断 JSON 对象中 key 是否存在且非 null/nil。
func Exists(json map[string]any, key string) bool {
	value, ok := json[key]
	return ok && value != nil
}

// MapValues 对对象每个值应用 fn，返回同键的新对象。
func MapValues(data map[string]any, fn func(any) any) map[string]any {
	out := make(map[string]any, len(data))
	for key, value := range data {
		out[key] = fn(value)
	}
	return out
}

// Consume 描述一种可接受的请求体 MIME。
type Consume struct {
	ContentType string
}

// CanConsumeForm 判断 consumes 列表是否包含 multipart/form-data。
func CanConsumeForm(consumes []Consume) bool {
	for _, consume := range consumes {
		if consume.ContentType == "multipart/form-data" {
			return true
		}
	}
	return false
}

// ResponseTransformer 把解析后的 JSON 值转换成目标模型。
type ResponseTransformer[T any] func(json any) T

// ApiResponse 是生成 API 方法返回的响应包装。
type ApiResponse[T any] interface {
	Value() (T, error)
}

// JSONApiResponse 在 Value 时解析 JSON 主体并应用 Transformer。
type JSONApiResponse[T any] struct {
	Raw         *http.Response
	Transformer ResponseTransformer[T]
}

// NewJSONApiResponse 创建 JSON 响应包装；transformer 为 nil 时直接把 JSON 解码为 T。
func NewJSONApiResponse[T any](raw *http.Response, transformer ResponseTransformer[T]) *JSONApiResponse[T] {
	return &JSONApiResponse[T]{Raw: raw, Transformer: transformer}
}

func (r *JSONApiResponse[T]) Value() (T, error) {
	var zero T
	if r.Raw == nil {
		return zero, errors.New("nil response")
	}
	body, err := io.ReadAll(r.Raw.Body)
	if err != nil {
		return zero, err
	}
	// 重新放回响应体，允许重复调用 Value（对应 TS Response.clone 的使用方式）。
	r.Raw.Body = io.NopCloser(bytes.NewReader(body))
	if r.Transformer != nil {
		var raw any
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &raw); err != nil {
				return zero, err
			}
		}
		return r.Transformer(raw), nil
	}
	var out T
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			return zero, err
		}
	}
	return out, nil
}

// VoidApiResponse 用于无响应体的接口。
type VoidApiResponse struct {
	Raw *http.Response
}

func (r *VoidApiResponse) Value() error {
	return nil
}

// BlobApiResponse 把响应体按原始字节返回（对应 TS 的 Blob）。
type BlobApiResponse struct {
	Raw *http.Response
}

func (r *BlobApiResponse) Value() ([]byte, error) {
	if r.Raw == nil {
		return nil, errors.New("nil response")
	}
	return io.ReadAll(r.Raw.Body)
}

// TextApiResponse 把响应体按文本返回。
type TextApiResponse struct {
	Raw *http.Response
}

func (r *TextApiResponse) Value() (string, error) {
	if r.Raw == nil {
		return "", errors.New("nil response")
	}
	body, err := io.ReadAll(r.Raw.Body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
