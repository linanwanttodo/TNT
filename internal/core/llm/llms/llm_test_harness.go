// 文件用途：LLM provider 请求测试辅助（拦截 HTTP 请求、校验 URL/method/headers/body）。
// 来源：core/llm/llms/llmTestHarness.ts
package llms

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
)

// LLMTestCase 是一次 provider 请求断言所需的数据。
type LLMTestCase struct {
	LLM             any
	MethodToTest    string
	Params          []any
	ExpectedRequest ExpectedRequest
	MockResponse    any
	MockStream      []string
}

// ExpectedRequest 是期望的请求快照。
type ExpectedRequest struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    map[string]any
}

type llmHarnessCapturedRequest struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    string
}

type llmHarnessMockTransport struct {
	mu           sync.Mutex
	requests     []llmHarnessCapturedRequest
	mockResponse any
	mockStream   []string
}

func (m *llmHarnessMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	bodyBytes, _ := io.ReadAll(req.Body)
	if req.Body != nil {
		req.Body.Close()
	}
	headers := map[string]string{}
	for name, values := range req.Header {
		if len(values) > 0 {
			headers[name] = values[0]
		}
	}
	m.mu.Lock()
	m.requests = append(m.requests, llmHarnessCapturedRequest{
		URL:     req.URL.String(),
		Method:  req.Method,
		Headers: headers,
		Body:    string(bodyBytes),
	})
	mockResponse := m.mockResponse
	mockStream := m.mockStream
	m.mu.Unlock()

	if mockStream != nil {
		var b strings.Builder
		for _, chunk := range mockStream {
			b.WriteString("data: ")
			b.WriteString(chunk)
			b.WriteString("\n\n")
		}
		return &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(bytes.NewReader([]byte(b.String()))),
			Request:    req,
		}, nil
	}

	payload, _ := json.Marshal(mockResponse)
	return &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(payload)),
		Request:    req,
	}, nil
}

// llmHarnessSetHTTPClient 通过反射在 LLM 实例（含嵌入字段）中查找并替换 HTTPClient。
func llmHarnessSetHTTPClient(llm any, client *http.Client) bool {
	v := reflect.ValueOf(llm)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return false
	}
	elem := v.Elem()
	if elem.Kind() == reflect.Struct {
		field := elem.FieldByName("HTTPClient")
		if field.IsValid() && field.CanSet() && field.Type() == reflect.TypeOf(client) {
			field.Set(reflect.ValueOf(client))
			return true
		}
		for i := 0; i < elem.NumField(); i++ {
			sub := elem.Field(i)
			if sub.Kind() == reflect.Pointer && !sub.IsNil() && sub.Elem().Kind() == reflect.Struct {
				if llmHarnessSetHTTPClient(sub.Interface(), client) {
					return true
				}
			}
			if sub.Kind() == reflect.Struct && sub.CanAddr() {
				if llmHarnessSetHTTPClient(sub.Addr().Interface(), client) {
					return true
				}
			}
		}
	}
	return false
}

func llmHarnessCoerceParam(value any, target reflect.Type) (reflect.Value, error) {
	if value == nil {
		return reflect.Zero(target), nil
	}
	v := reflect.ValueOf(value)
	if v.Type().AssignableTo(target) {
		return v, nil
	}
	if target.Kind() == reflect.Func {
		return reflect.MakeFunc(target, func(args []reflect.Value) []reflect.Value {
			out := make([]reflect.Value, target.NumOut())
			for i := range out {
				out[i] = reflect.Zero(target.Out(i))
			}
			return out
		}), nil
	}
	return reflect.Value{}, fmt.Errorf("cannot use %T as %s", value, target)
}

// RunLlmTest 执行一次 provider 方法调用并断言发出的 HTTP 请求。
func RunLlmTest(tc LLMTestCase) error {
	transport := &llmHarnessMockTransport{mockResponse: tc.MockResponse, mockStream: tc.MockStream}
	if !llmHarnessSetHTTPClient(tc.LLM, &http.Client{Transport: transport}) {
		return errors.New("could not inject mock HTTPClient into LLM instance")
	}

	method := reflect.ValueOf(tc.LLM).MethodByName(tc.MethodToTest)
	if !method.IsValid() {
		return fmt.Errorf("Method %s does not exist on the LLM instance.", tc.MethodToTest)
	}
	methodType := method.Type()
	args := make([]reflect.Value, 0, methodType.NumIn())
	for i := 0; i < methodType.NumIn(); i++ {
		var raw any
		if i < len(tc.Params) {
			raw = tc.Params[i]
		}
		param, err := llmHarnessCoerceParam(raw, methodType.In(i))
		if err != nil {
			return err
		}
		args = append(args, param)
	}

	results := method.Call(args)
	for _, result := range results {
		if result.Kind() == reflect.Interface && !result.IsNil() {
			if err, ok := result.Interface().(error); ok && err != nil {
				return err
			}
		}
	}

	if len(transport.requests) != 1 {
		return fmt.Errorf("expected 1 fetch call, got %d", len(transport.requests))
	}
	request := transport.requests[0]
	if request.URL != tc.ExpectedRequest.URL {
		return fmt.Errorf("url: got %q, want %q", request.URL, tc.ExpectedRequest.URL)
	}
	if request.Method != tc.ExpectedRequest.Method {
		return fmt.Errorf("method: got %q, want %q", request.Method, tc.ExpectedRequest.Method)
	}
	if tc.ExpectedRequest.Headers != nil {
		for key, want := range tc.ExpectedRequest.Headers {
			got := request.Headers[http.CanonicalHeaderKey(key)]
			if got != want {
				return fmt.Errorf("header %s: got %q, want %q", key, got, want)
			}
		}
	}
	if tc.ExpectedRequest.Body != nil {
		var actual map[string]any
		if err := json.Unmarshal([]byte(request.Body), &actual); err != nil {
			return err
		}
		wantBytes, _ := json.Marshal(tc.ExpectedRequest.Body)
		var want map[string]any
		_ = json.Unmarshal(wantBytes, &want)
		if !reflect.DeepEqual(actual, want) {
			return fmt.Errorf("body: got %v, want %v", actual, want)
		}
	}
	return nil
}
