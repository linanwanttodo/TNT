// 本文件负责响应流读取与 SSE / 逐行 JSON 解析。
//
// 来源：packages/fetch/src/stream.ts
package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"unicode/utf8"
)

// ToAsyncIterable 逐块读取 io.Reader。
func ToAsyncIterable(reader io.Reader) func(yield func([]byte, error) bool) {
	return func(yield func([]byte, error) bool) {
		buf := make([]byte, 32*1024)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				if !yield(chunk, nil) {
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					return
				}
				yield(nil, err)
				return
			}
		}
	}
}

// StreamResponse 按 UTF-8 文本流式返回响应体。
// 状态码 499 表示客户端取消，直接返回；非 200 抛出响应体文本作为错误；
// 流中断（Premature Close）按是否已收到数据给出对应错误。
func StreamResponse(resp *Response, onComplete func()) func(yield func(string, error) bool) {
	return func(yield func(string, error) bool) {
		if resp.StatusCode == 499 {
			return
		}
		if resp.StatusCode != 200 {
			bodyText, _ := io.ReadAll(resp.Body)
			yield("", errors.New(string(bodyText)))
			return
		}
		if resp.Body == nil {
			yield("", errors.New("No response body returned."))
			return
		}

		chunks := 0
		buf := make([]byte, 32*1024)
		pending := []byte{}
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				pending = append(pending, buf[:n]...)
				text, rest := splitCompleteUTF8(pending)
				pending = rest
				if text != "" {
					if !yield(text, nil) {
						return
					}
					chunks++
				}
			}
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					if len(pending) > 0 {
						if !yield(string(pending), nil) {
							return
						}
						chunks++
					}
					break
				}
				if isAborted(resp, readErr) {
					return
				}
				if isPrematureClose(readErr) {
					if chunks == 0 {
						yield("", errors.New("Stream was closed before any data was received. Try again. (Premature Close)"))
					} else {
						yield("", errors.New("The response was cancelled mid-stream. Try again. (Premature Close)."))
					}
					return
				}
				yield("", readErr)
				return
			}
		}

		if onComplete != nil {
			onComplete()
		}
	}
}

func isAborted(resp *Response, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if resp != nil && resp.Request != nil && resp.Request.Context().Err() != nil {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "context canceled") || strings.Contains(msg, "abort")
}

func isPrematureClose(err error) bool {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "premature close") || strings.Contains(msg, "unexpected eof") ||
		strings.Contains(msg, "connection reset")
}

// splitCompleteUTF8 拆出完整 UTF-8 前缀，尾部不完整的多字节序列留待下一块。
func splitCompleteUTF8(data []byte) (string, []byte) {
	for i := len(data) - 1; i >= 0 && i >= len(data)-3; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				return string(data[:i]), data[i:]
			}
			break
		}
	}
	if !utf8.FullRune(data) {
		return "", data
	}
	return string(data), nil
}

// ParseDataLine 解析一行 SSE 数据（去掉 data: 前缀），处理错误字段与畸形 JSON。
func ParseDataLine(line string) (any, error) {
	var jsonText string
	if strings.HasPrefix(line, "data: ") {
		jsonText = line[len("data: "):]
	} else {
		jsonText = line[len("data:"):]
	}

	var data any
	if err := json.Unmarshal([]byte(jsonText), &data); err != nil {
		return nil, fmt.Errorf("Malformed JSON sent from server: %s", jsonText)
	}

	if obj, ok := data.(map[string]any); ok {
		if errVal, exists := obj["error"]; exists && isTruthy(errVal) {
			if errObj, ok := errVal.(map[string]any); ok {
				if msg, ok := errObj["message"]; ok {
					log.Printf("Error in streamed response: %v", errObj)
					return nil, fmt.Errorf("Error streaming response: %v", msg)
				}
			}
			marshaled, _ := json.Marshal(errVal)
			return nil, fmt.Errorf("Error streaming response: %s", string(marshaled))
		}
	}

	return data, nil
}

// isTruthy 对齐 JS 的真值判断（用于 data 与 error 字段）。
func isTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return t != ""
	default:
		return true
	}
}

func parseSseLine(line string) (done bool, data any, present bool) {
	if strings.HasPrefix(line, "data:[DONE]") || strings.HasPrefix(line, "data: [DONE]") {
		return true, nil, false
	}
	if strings.HasPrefix(line, "data:") {
		d, err := ParseDataLine(line)
		if err != nil {
			return false, err, true
		}
		return false, d, isTruthy(d)
	}
	return false, nil, false
}

// StreamSse 逐行解析 SSE 流，遇 data:[DONE] / data: [DONE] 停止产出但继续读完流。
func StreamSse(resp *Response) func(yield func(any, error) bool) {
	return func(yield func(any, error) bool) {
		buffer := ""
		for value, err := range StreamResponse(resp, nil) {
			if err != nil {
				yield(nil, err)
				return
			}
			buffer += value
			for {
				position := strings.Index(buffer, "\n")
				if position < 0 {
					break
				}
				line := buffer[:position]
				buffer = buffer[position+1:]
				done, data, present := parseSseLine(line)
				if done {
					break
				}
				if present {
					if parseErr, isErr := data.(error); isErr {
						yield(nil, parseErr)
						return
					}
					if !yield(data, nil) {
						return
					}
				}
			}
		}
		if buffer != "" {
			done, data, present := parseSseLine(buffer)
			if !done && present {
				if err, isErr := data.(error); isErr {
					yield(nil, err)
					return
				}
				yield(data, nil)
			}
		}
	}
}

// StreamJSON 逐行解析 JSON 流；请求正常结束（completed）时也尝试解析最后残留的 buffer。
func StreamJSON(resp *Response) func(yield func(any, error) bool) {
	return func(yield func(any, error) bool) {
		buffer := ""
		completed := false
		for value, err := range StreamResponse(resp, func() { completed = true }) {
			if err != nil {
				yield(nil, err)
				return
			}
			buffer += value
			for {
				position := strings.Index(buffer, "\n")
				if position < 0 {
					break
				}
				line := buffer[:position]
				buffer = buffer[position+1:]
				var data any
				if jsonErr := json.Unmarshal([]byte(line), &data); jsonErr != nil {
					yield(nil, fmt.Errorf("Malformed JSON sent from server: %s", line))
					return
				}
				if !yield(data, nil) {
					return
				}
			}
		}
		if completed && buffer != "" {
			var data any
			if jsonErr := json.Unmarshal([]byte(buffer), &data); jsonErr != nil {
				yield(nil, fmt.Errorf("Malformed JSON sent from server: %s", buffer))
				return
			}
			yield(data, nil)
		}
	}
}
