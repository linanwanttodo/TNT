// 平台 API 请求客户端：无鉴权头，先校验配置来源的 base URL 再请求。
//
// 来源：core/utils/apiClient.ts
package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ApiRequestOptions 是一次 API 请求的可选项。
type ApiRequestOptions struct {
	Method  string
	Body    any
	Headers map[string]string
}

// ApiResponse 是解析后的 API 响应。
type ApiResponse[T any] struct {
	Data   T
	Status int
	OK     bool
}

// AuthenticationRequiredError 在用户未认证时抛出。
type AuthenticationRequiredError struct {
	Message string
}

func (e *AuthenticationRequiredError) Error() string {
	if e.Message == "" {
		return "Not authenticated. Hub integration has been removed."
	}
	return e.Message
}

// ApiRequestError 是请求失败时抛出的错误。
type ApiRequestError struct {
	Status     int
	StatusText string
	Response   string
}

func (e *ApiRequestError) Error() string {
	if e.Response != "" {
		return fmt.Sprintf("API request failed: %d %s - %s", e.Status, e.StatusText, e.Response)
	}
	return fmt.Sprintf("API request failed: %d %s", e.Status, e.StatusText)
}

// assertConfiguredHTTPURL 委托 util 的公网守卫：协议必须 http/https，
// host 作为显式受信任主机放行（等价 TS 的 assertConfiguredHttpUrl）。
func assertConfiguredHTTPURL(raw string) error {
	_, err := util.AssertConfiguredHTTPURL(raw)
	return err
}

// MakeAuthenticatedRequest 向平台 API 发起请求（无鉴权头）。
func MakeAuthenticatedRequest[T any](
	ctx context.Context,
	endpoint string,
	options ApiRequestOptions,
) (ApiResponse[T], error) {
	var zero ApiResponse[T]
	method := options.Method
	if method == "" {
		method = http.MethodGet
	}

	var bodyReader io.Reader
	if options.Body != nil {
		switch body := options.Body.(type) {
		case string:
			bodyReader = strings.NewReader(body)
		default:
			encoded, err := json.Marshal(body)
			if err != nil {
				return zero, err
			}
			bodyReader = bytes.NewReader(encoded)
		}
	}

	base, err := url.Parse(util.Env.APIBase)
	if err != nil {
		return zero, fmt.Errorf("Request failed: %v", err)
	}
	targetURL, err := base.Parse(endpoint)
	if err != nil {
		return zero, fmt.Errorf("Request failed: %v", err)
	}

	log := util.GetLogger()
	log.Debug(fmt.Sprintf("Making %s request to: %s", method, targetURL.String()))

	// apiBase 来自配置，fetch 前先校验；guard 错误并入下方 catch 当作请求失败。
	if err := assertConfiguredHTTPURL(targetURL.String()); err != nil {
		log.Error(fmt.Sprintf("Network/request error: %s", err.Error()))
		return zero, fmt.Errorf("Request failed: %s", err.Error())
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL.String(), bodyReader)
	if err != nil {
		log.Error(fmt.Sprintf("Network/request error: %s", err.Error()))
		return zero, fmt.Errorf("Request failed: %s", err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range options.Headers {
		req.Header.Set(key, value)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Error(fmt.Sprintf("Network/request error: %s", err.Error()))
		return zero, fmt.Errorf("Request failed: %s", err.Error())
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Error(fmt.Sprintf("Network/request error: %s", err.Error()))
		return zero, fmt.Errorf("Request failed: %s", err.Error())
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errorText := string(responseBody)
		statusText := strings.TrimPrefix(resp.Status, fmt.Sprintf("%d ", resp.StatusCode))
		if statusText == resp.Status {
			statusText = resp.Status
		}
		log.Error(fmt.Sprintf("API request failed: %d %s", resp.StatusCode, errorText))
		return zero, &ApiRequestError{Status: resp.StatusCode, StatusText: statusText, Response: errorText}
	}

	var data T
	contentType := resp.Header.Get("content-type")
	if strings.Contains(contentType, "application/json") {
		if len(responseBody) > 0 {
			if err := json.Unmarshal(responseBody, &data); err != nil {
				log.Error(fmt.Sprintf("Network/request error: %s", err.Error()))
				return zero, fmt.Errorf("Request failed: %s", err.Error())
			}
		}
	} else if target, ok := any(&data).(*string); ok {
		*target = string(responseBody)
	} else if len(responseBody) > 0 {
		_ = json.Unmarshal(responseBody, &data)
	}

	log.Debug(fmt.Sprintf("API request successful: %d", resp.StatusCode))
	return ApiResponse[T]{Data: data, Status: resp.StatusCode, OK: true}, nil
}

// Get 是 GET 请求的便捷函数。
func Get[T any](ctx context.Context, endpoint string, headers map[string]string) (ApiResponse[T], error) {
	return MakeAuthenticatedRequest[T](ctx, endpoint, ApiRequestOptions{Method: http.MethodGet, Headers: headers})
}

// Post 是 POST 请求的便捷函数。
func Post[T any](ctx context.Context, endpoint string, body any, headers map[string]string) (ApiResponse[T], error) {
	return MakeAuthenticatedRequest[T](ctx, endpoint, ApiRequestOptions{Method: http.MethodPost, Body: body, Headers: headers})
}

// Put 是 PUT 请求的便捷函数。
func Put[T any](ctx context.Context, endpoint string, body any, headers map[string]string) (ApiResponse[T], error) {
	return MakeAuthenticatedRequest[T](ctx, endpoint, ApiRequestOptions{Method: http.MethodPut, Body: body, Headers: headers})
}

// Delete 是 DELETE 请求的便捷函数。
func Delete[T any](ctx context.Context, endpoint string, headers map[string]string) (ApiResponse[T], error) {
	return MakeAuthenticatedRequest[T](ctx, endpoint, ApiRequestOptions{Method: http.MethodDelete, Headers: headers})
}
