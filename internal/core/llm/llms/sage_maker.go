// 文件用途：AWS SageMaker runtime provider（invoke / invoke-with-response-stream，
// SigV4 签名，支持 Completion API 与 Message API 两种请求体）。
// 来源：core/llm/llms/SageMaker.ts
package llms

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SageMaker 是 sagemaker provider。
type SageMaker struct {
	*providerBase
}

// NewSageMaker 创建 SageMaker 实例。
func NewSageMaker(options core.LLMOptions) *SageMaker {
	defaults := core.LLMOptions{
		Region:                "us-west-2",
		ContextLength:         200000,
		MaxEmbeddingBatchSize: 1,
	}
	b := newProviderBase("sagemaker", defaults, options)
	s := &SageMaker{providerBase: b}
	if options.APIBase == "" {
		b.APIBase = fmt.Sprintf("https://runtime.sagemaker.%s.amazonaws.com", b.Region)
	}
	if b.Profile == "" {
		b.Profile = "sagemaker"
	}
	b.streamCompleteHook = s.streamComplete
	b.streamChatHook = s.streamChat
	b.embedHook = s.embed
	return s
}

type sageMakerCredentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// getCredentials 读取 AWS 凭证：环境变量优先，其次 ~/.aws/credentials 指定 profile，最后 default。
func (s *SageMaker) getCredentials() sageMakerCredentials {
	if id := os.Getenv("AWS_ACCESS_KEY_ID"); id != "" {
		return sageMakerCredentials{
			AccessKeyID:     id,
			SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
			SessionToken:    os.Getenv("AWS_SESSION_TOKEN"),
		}
	}
	if creds, ok := sageMakerReadCredentialsProfile(s.Profile); ok {
		return creds
	}
	if creds, ok := sageMakerReadCredentialsProfile("default"); ok {
		return creds
	}
	return sageMakerCredentials{}
}

func sageMakerReadCredentialsProfile(profile string) (sageMakerCredentials, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return sageMakerCredentials{}, false
	}
	path := filepath.Join(home, ".aws", "credentials")
	data, err := os.ReadFile(path)
	if err != nil {
		return sageMakerCredentials{}, false
	}
	section := ""
	var creds sageMakerCredentials
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			continue
		}
		if section != profile {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "aws_access_key_id":
			creds.AccessKeyID = strings.TrimSpace(value)
		case "aws_secret_access_key":
			creds.SecretAccessKey = strings.TrimSpace(value)
		case "aws_session_token":
			creds.SessionToken = strings.TrimSpace(value)
		}
	}
	if creds.AccessKeyID == "" {
		return sageMakerCredentials{}, false
	}
	return creds, true
}

// sagemakerRequest 对 SageMaker 端点发起带 SigV4 签名的请求。
func (s *SageMaker) sagemakerRequest(ctx context.Context, endpointName string, body []byte, stream bool) (*http.Response, error) {
	operation := "invoke"
	if stream {
		operation = "invoke-with-response-stream"
	}
	base := s.APIBase
	if base == "" {
		base = fmt.Sprintf("https://runtime.sagemaker.%s.amazonaws.com", s.Region)
	}
	endpointURL := fmt.Sprintf("%s/endpoints/%s/%s", strings.TrimRight(base, "/"), endpointName, operation)
	creds := s.getCredentials()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("CustomAttributes", "accept_eula=false")
	if stream {
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
	}
	sageMakerSignV4(req, body, creds, s.Region, "sagemaker", time.Now().UTC())
	client := s.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if !respIsOK(resp) {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d from SageMaker: %s", resp.StatusCode, string(raw))
	}
	return resp, nil
}

// sageMakerSignV4 对请求做 AWS Signature Version 4 签名。
func sageMakerSignV4(req *http.Request, body []byte, creds sageMakerCredentials, region, service string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sageMakerSHA256Hex(body)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	}

	host := req.URL.Host
	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := sageMakerEncodeCanonicalQuery(req.URL.Query())
	signedHeaders := []string{"content-type", "host", "x-amz-content-sha256", "x-amz-date"}
	if creds.SessionToken != "" {
		signedHeaders = append(signedHeaders, "x-amz-security-token")
	}
	var canonicalHeaders strings.Builder
	for _, h := range signedHeaders {
		value := ""
		switch h {
		case "host":
			value = host
		default:
			value = strings.TrimSpace(req.Header.Get(h))
		}
		canonicalHeaders.WriteString(h + ":" + value + "\n")
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		strings.Join(signedHeaders, ";"),
		payloadHash,
	}, "\n")
	credentialScope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sageMakerSHA256Hex([]byte(canonicalRequest)),
	}, "\n")
	signingKey := sageMakerHMACSHA256([]byte("AWS4"+creds.SecretAccessKey), dateStamp)
	signingKey = sageMakerHMACSHA256(signingKey, region)
	signingKey = sageMakerHMACSHA256(signingKey, service)
	signingKey = sageMakerHMACSHA256(signingKey, "aws4_request")
	signature := hex.EncodeToString(sageMakerHMACSHA256(signingKey, stringToSign))
	authorization := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.AccessKeyID, credentialScope, strings.Join(signedHeaders, ";"), signature,
	)
	req.Header.Set("Authorization", authorization)
}

func sageMakerEncodeCanonicalQuery(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	clone := url.Values{}
	for k, v := range values {
		clone[k] = v
	}
	return clone.Encode()
}

func sageMakerSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sageMakerHMACSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// streamComplete 使用 Completion API 工具包生成请求并解析流式响应。
func (s *SageMaker) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
	payload := map[string]any{
		"inputs":     prompt,
		"prompt":     prompt,
		"parameters": options,
		"stream":     true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := s.sagemakerRequest(ctx, options.Model, body, true)
	if err != nil {
		return err
	}
	return s.readStreamEvents(resp, func(text string) error {
		return emit(text)
	})
}

// streamChat 使用 Message API 工具包生成请求并解析流式响应。
func (s *SageMaker) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	payload := map[string]any{
		"messages":         messages,
		"max_tokens":       options.MaxTokens,
		"temperature":      options.Temperature,
		"top_p":            options.TopP,
		"top_k":            options.TopK,
		"stop":             options.Stop,
		"frequencyPenalty": options.FrequencyPenalty,
		"presencePenalty":  options.PresencePenalty,
		"stream":           true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := s.sagemakerRequest(ctx, options.Model, body, true)
	if err != nil {
		return err
	}
	return s.readStreamEvents(resp, func(text string) error {
		return emit(core.ChatMessage{Role: "assistant", Content: text})
	})
}

// readStreamEvents 解码 AWS event-stream 中的 PayloadPart 并解析其中的模型文本。
func (s *SageMaker) readStreamEvents(resp *http.Response, onText func(string) error) error {
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	buffer := ""
	for {
		payload, err := sageMakerReadEventMessage(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		var event struct {
			PayloadPart struct {
				Bytes string `json:"Bytes"`
			} `json:"PayloadPart"`
		}
		if err := json.Unmarshal(payload, &event); err != nil || event.PayloadPart.Bytes == "" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(event.PayloadPart.Bytes)
		if err != nil {
			continue
		}
		buffer += string(decoded)
		for {
			idx := strings.Index(buffer, "\n")
			if idx < 0 {
				break
			}
			line := buffer[:idx]
			buffer = buffer[idx+1:]
			text, ok := sageMakerTextFromLine(line)
			if ok {
				if err := onText(text); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// sageMakerReadEventMessage 读取一条 AWS event-stream 消息的 payload。
func sageMakerReadEventMessage(r *bufio.Reader) ([]byte, error) {
	prelude := make([]byte, 12)
	if _, err := io.ReadFull(r, prelude); err != nil {
		return nil, err
	}
	totalLen := binary.BigEndian.Uint32(prelude[0:4])
	headersLen := binary.BigEndian.Uint32(prelude[4:8])
	if totalLen < 16 {
		return nil, errors.New("invalid event-stream message")
	}
	rest := make([]byte, totalLen-12)
	if _, err := io.ReadFull(r, rest); err != nil {
		return nil, err
	}
	headersEnd := int(headersLen)
	payloadEnd := len(rest) - 4
	if headersEnd > payloadEnd {
		return nil, errors.New("invalid event-stream message")
	}
	return rest[headersEnd:payloadEnd], nil
}

// sageMakerTextFromLine 解析一行 OpenAI 风格或 token 风格文本。
func sageMakerTextFromLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "data:"))
	if trimmed == "" {
		return "", false
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(trimmed), &data); err != nil {
		return "", false
	}
	if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]any); ok {
			if delta, ok := choice["delta"].(map[string]any); ok {
				if content, ok := delta["content"].(string); ok {
					return content, true
				}
			}
			if text, ok := choice["text"].(string); ok {
				return text, true
			}
		}
	}
	if token, ok := data["token"].(map[string]any); ok {
		if text, ok := token["text"].(string); ok {
			return text, true
		}
	}
	return "", false
}

// embed 调用 InvokeEndpoint 生成向量。
func (s *SageMaker) embed(ctx context.Context, chunks []string) ([][]float64, error) {
	payload := map[string]any{
		"inputs":    chunks,
		"normalize": true,
	}
	if s.RequestOptions != nil {
		for k, v := range s.RequestOptions.ExtraBodyProperties {
			payload[k] = v
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	resp, err := s.sagemakerRequest(ctx, s.Model, body, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	decoded, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var responseBody map[string]any
	if err := json.Unmarshal(decoded, &responseBody); err != nil {
		return nil, fmt.Errorf("Failed to parse response from SageMaker:\n%s\nError: %v", string(decoded), err)
	}
	for _, key := range []string{"embedding", "embeddings"} {
		if value, ok := responseBody[key]; ok {
			return toFloatMatrix(value)
		}
	}
	return toFloatMatrix(responseBody)
}

// toFloatMatrix 把任意 JSON 数值嵌套转成二维 float64。
func toFloatMatrix(value any) ([][]float64, error) {
	switch v := value.(type) {
	case []any:
		if len(v) == 0 {
			return [][]float64{}, nil
		}
		if _, isList := v[0].([]any); isList {
			out := make([][]float64, 0, len(v))
			for _, item := range v {
				row, err := toFloatRow(item)
				if err != nil {
					return nil, err
				}
				out = append(out, row)
			}
			return out, nil
		}
		row, err := toFloatRow(v)
		if err != nil {
			return nil, err
		}
		return [][]float64{row}, nil
	case []float64:
		return [][]float64{v}, nil
	default:
		return nil, fmt.Errorf("unexpected embedding payload type %T", value)
	}
}

func toFloatRow(value any) ([]float64, error) {
	switch v := value.(type) {
	case []any:
		row := make([]float64, 0, len(v))
		for _, item := range v {
			switch n := item.(type) {
			case float64:
				row = append(row, n)
			case json.Number:
				f, err := n.Float64()
				if err != nil {
					return nil, err
				}
				row = append(row, f)
			default:
				return nil, fmt.Errorf("unexpected embedding value type %T", item)
			}
		}
		return row, nil
	case []float64:
		return v, nil
	default:
		return nil, fmt.Errorf("unexpected embedding row type %T", value)
	}
}

// 保证 util 包在凭证告警路径被使用（与原实现 console.warn 语义对应）。
func (s *SageMaker) warnProfileFallback() {
	util.GetLogger().Warn(fmt.Sprintf("AWS profile with name %s not found in ~/.aws/credentials, using default profile", s.Profile))
}
