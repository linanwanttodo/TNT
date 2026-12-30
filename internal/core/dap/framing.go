// DAP 消息帧：Content-Length 头 + JSON 字节块，容忍分片与非协议垃圾输出。
//
// 来源：core/dap/framing.ts
package dap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	headerTerminator = "\r\n\r\n"
	headerToken      = "content-length:"
	maxJunkBytes     = 16_384
)

var (
	contentLengthLineRe = regexp.MustCompile(`(?i)^content-length\s*:\s*(\d+)\s*$`)
	headerLineBreakRe   = regexp.MustCompile(`\r?\n`)
)

// EncodeDapMessage 把消息编码为 Content-Length 帧；长度按 UTF-8 字节数计算。
func EncodeDapMessage(message any) ([]byte, error) {
	body, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	out := make([]byte, 0, len(header)+len(body))
	out = append(out, header...)
	out = append(out, body...)
	return out, nil
}

// DapFramer 增量解析 DAP 帧，并记录被丢弃的非协议字节。
type DapFramer struct {
	buffer  []byte
	skipped []string
}

// NewDapFramer 创建新的帧解析器。
func NewDapFramer() *DapFramer {
	return &DapFramer{}
}

// Skipped 返回因不是合法帧而被丢弃的文本片段。
func (f *DapFramer) Skipped() []string {
	return f.skipped
}

// Push 追加新到达的字节块。
func (f *DapFramer) Push(chunk []byte) {
	if len(f.buffer) == 0 {
		f.buffer = append([]byte(nil), chunk...)
		return
	}
	f.buffer = append(f.buffer, chunk...)
}

// Next 读取下一个完整的消息体；缓冲里还没有完整消息时返回 false。
// 头部之前的非协议字节会被丢弃并记入 skipped。
func (f *DapFramer) Next() (string, bool) {
	for {
		if !f.alignToHeader() {
			return "", false
		}
		headerEnd := bytes.Index(f.buffer, []byte(headerTerminator))
		if headerEnd < 0 {
			// 尚未收全的头部不算垃圾；但缓冲过大且开头不是头部时整段丢弃
			if len(f.buffer) > maxJunkBytes && !f.startsWithHeader() {
				f.dropAll()
			}
			return "", false
		}
		header := string(f.buffer[:headerEnd])
		length, ok := parseContentLength(header)
		if !ok {
			f.skipped = append(f.skipped, header)
			f.dropHeader(headerEnd + len(headerTerminator))
			continue
		}
		bodyStart := headerEnd + len(headerTerminator)
		if len(f.buffer) < bodyStart+length {
			// 大响应分多块到达：保留已收到的完整部分
			return "", false
		}
		body := string(f.buffer[bodyStart : bodyStart+length])
		f.buffer = f.buffer[bodyStart+length:]
		return body, true
	}
}

func (f *DapFramer) startsWithHeader() bool {
	if len(f.buffer) < len(headerToken) {
		head := strings.ToLower(string(f.buffer))
		return strings.HasPrefix(headerToken, head)
	}
	return strings.HasPrefix(strings.ToLower(string(f.buffer[:len(headerToken)])), headerToken)
}

func (f *DapFramer) alignToHeader() bool {
	if len(f.buffer) == 0 {
		return false
	}
	scanLen := len(f.buffer)
	if scanLen > maxJunkBytes {
		scanLen = maxJunkBytes
	}
	scan := strings.ToLower(string(f.buffer[:scanLen]))
	at := strings.Index(scan, headerToken)
	if at == 0 {
		return true
	}
	if at < 0 {
		if len(scan) < len(headerToken) && strings.HasPrefix(headerToken, scan) {
			return false
		}
		if len(f.buffer) >= maxJunkBytes {
			f.dropAll()
		}
		return false
	}
	f.skipped = append(f.skipped, string(f.buffer[:at]))
	f.buffer = f.buffer[at:]
	return true
}

func (f *DapFramer) dropHeader(bytesCount int) {
	if bytesCount > len(f.buffer) {
		bytesCount = len(f.buffer)
	}
	f.buffer = f.buffer[bytesCount:]
}

func (f *DapFramer) dropAll() {
	text := string(f.buffer)
	if len(text) > 200 {
		text = text[:200]
	}
	f.skipped = append(f.skipped, text)
	f.buffer = []byte{}
}

func parseContentLength(header string) (int, bool) {
	for _, line := range headerLineBreakRe.Split(header, -1) {
		match := contentLengthLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		length, err := strconv.Atoi(match[1])
		if err != nil || length < 0 {
			return 0, false
		}
		return length, true
	}
	return 0, false
}
