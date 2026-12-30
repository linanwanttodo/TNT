// 文件说明：为 Hub 的 /ws 连接提供 Noise XX 端到端加密支持。
// 主机在配对时通过公钥对外表明身份；客户端在 WebSocket 打开后发送 Base64 编码的
// Noise XX 握手帧，主机作为响应方完成握手，随后所有 AHP 文本帧都以 Base64 密文收发。
package hub

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/e2ee"
	"github.com/gorilla/websocket"
)

const (
	// e2eeStoreFile 保存每台机器的主机静态密钥与“强制加密”设置。
	e2eeStoreFile = "e2ee.json"
	// e2eeHandshakeTimeout 是 Base64 Noise XX 握手的最长等待时间，与手机端保持一致。
	e2eeHandshakeTimeout = 10 * time.Second
)

// E2EEInfo 描述当前主机的端到端加密配置，供配对与设置接口返回。
type E2EEInfo struct {
	Protocol          string `json:"protocol"`
	HostPublicKey     string `json:"hostPublicKey"`
	RequireEncryption bool   `json:"requireEncryption"`
}

// e2eeSettings 是 e2ee.json 的持久化结构，按机器保存主机密钥和开关。
type e2eeSettings struct {
	PrivateKey        string `json:"privateKey"`
	RequireEncryption bool   `json:"requireEncryption"`
}

// E2EEStatus 返回当前主机 Noise 静态公钥与“强制加密”设置。
func (h *Hub) E2EEStatus() E2EEInfo {
	h.e2eeMu.RLock()
	defer h.e2eeMu.RUnlock()
	return E2EEInfo{
		Protocol:          e2ee.ProtocolName,
		HostPublicKey:     h.hostKey.Public.String(),
		RequireEncryption: h.requireEncryption || h.envRequireEncryption,
	}
}

// requireEncryptionFromEnv 解析 BAREZEN_REQUIRE_ENCRYPTION；除空值、0、false、no、off 外均视为开启。
func requireEncryptionFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BAREZEN_REQUIRE_ENCRYPTION"))) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// HostPublicKey 返回主机用于 Noise XX 的静态公钥。
func (h *Hub) HostPublicKey() e2ee.PublicKey {
	h.e2eeMu.RLock()
	defer h.e2eeMu.RUnlock()
	return h.hostKey.Public
}

// RequireEncryption 返回当前机器是否拒绝未加密的 WebSocket 连接；
// 持久化开关与环境变量任一为真即视为强制加密。
func (h *Hub) RequireEncryption() bool {
	h.e2eeMu.RLock()
	defer h.e2eeMu.RUnlock()
	return h.requireEncryption || h.envRequireEncryption
}

// SetRequireEncryption 更新并持久化当前机器的“强制加密”设置。
func (h *Hub) SetRequireEncryption(require bool) error {
	h.e2eeMu.Lock()
	defer h.e2eeMu.Unlock()
	prev := h.requireEncryption
	h.requireEncryption = require
	if err := h.saveE2EELocked(); err != nil {
		h.requireEncryption = prev
		return err
	}
	return nil
}

// SetHostKey 设置主机 Noise 静态密钥并持久化，用于与配对服务使用同一主机身份。
func (h *Hub) SetHostKey(kp e2ee.KeyPair) error {
	if kp.PrivateKeyBytes() == nil {
		return errors.New("e2ee: invalid host key pair")
	}
	h.e2eeMu.Lock()
	defer h.e2eeMu.Unlock()
	prev := h.hostKey
	h.hostKey = kp
	if err := h.saveE2EELocked(); err != nil {
		h.hostKey = prev
		return err
	}
	return nil
}

// loadE2EEState 从数据目录加载主机密钥与强制加密设置，缺失或损坏时生成新密钥。
func (h *Hub) loadE2EEState() {
	h.e2eeMu.Lock()
	defer h.e2eeMu.Unlock()
	path := filepath.Join(h.dataDir, e2eeStoreFile)
	if data, err := os.ReadFile(path); err == nil {
		var st e2eeSettings
		if err := json.Unmarshal(data, &st); err == nil {
			h.requireEncryption = st.RequireEncryption
			if raw, err := decodeBase64Frame([]byte(st.PrivateKey)); err == nil && len(raw) == 32 {
				if kp, err := e2ee.KeyPairFromPrivateBytes(raw); err == nil {
					h.hostKey = kp
				}
			}
		} else {
			Logf("hub: 忽略损坏的 E2EE 配置文件 %s: %v", path, err)
		}
	}
	if h.hostKey.PrivateKeyBytes() != nil {
		return
	}
	kp, err := e2ee.GenerateKeyPair()
	if err != nil {
		Logf("hub: 生成主机 E2EE 密钥失败: %v", err)
		return
	}
	h.hostKey = kp
	if err := h.saveE2EELocked(); err != nil {
		Logf("hub: 保存 E2EE 配置失败: %v", err)
	}
}

// saveE2EELocked 以 0600 权限原子写出 E2EE 配置，调用方需持有 e2eeMu。
func (h *Hub) saveE2EELocked() error {
	st := e2eeSettings{
		PrivateKey:        base64.StdEncoding.EncodeToString(h.hostKey.PrivateKeyBytes()),
		RequireEncryption: h.requireEncryption,
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(h.dataDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(h.dataDir, e2eeStoreFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// decodeBase64Frame 解码 WebSocket 文本帧中的 Base64 载荷，兼容有无填充两种编码。
func decodeBase64Frame(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil, errors.New("empty frame")
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(text)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid base64 frame: %w", err)
	}
	return raw, nil
}

// isNoiseInitFrame 判断首帧是否为 Base64 编码的 Noise XX 第一条握手消息（32 字节临时公钥）。
func isNoiseInitFrame(data []byte) bool {
	raw, err := decodeBase64Frame(data)
	return err == nil && len(raw) == 32
}

// wsCodec 在 WebSocket 文本帧与 AHP JSON 明文之间转换；
// enc 为空时明文直通，否则每条帧都进行 Base64 编解码与 AEAD 加解密。
type wsCodec struct {
	conn *websocket.Conn
	enc  *e2ee.Conn
}

// readMessage 读取一条 WebSocket 文本帧，加密模式下解密为明文。
func (c *wsCodec) readMessage() ([]byte, error) {
	_, data, err := c.conn.ReadMessage()
	if err != nil {
		return nil, err
	}
	if c.enc == nil {
		return data, nil
	}
	raw, err := decodeBase64Frame(data)
	if err != nil {
		return nil, err
	}
	return c.enc.Decrypt(raw)
}

// writeMessage 写出一条 WebSocket 文本帧，加密模式下先加密并 Base64 编码。
func (c *wsCodec) writeMessage(data []byte) error {
	if c.enc == nil {
		return c.conn.WriteMessage(websocket.TextMessage, data)
	}
	ciphertext, err := c.enc.Encrypt(data)
	if err != nil {
		return err
	}
	payload := base64.StdEncoding.EncodeToString(ciphertext)
	return c.conn.WriteMessage(websocket.TextMessage, []byte(payload))
}

// wsHandshakeStream 将 Base64 编码的 Noise 握手帧适配为 internal/e2ee 期望的
// 两字节大端长度前缀读写器；首帧由调用方预读后传入。
type wsHandshakeStream struct {
	conn      *websocket.Conn
	first     []byte
	firstUsed bool
	pending   []byte
}

// Read 按帧补上两字节长度头并依次交给 e2ee 握手状态机读取。
func (s *wsHandshakeStream) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		var payload []byte
		if !s.firstUsed {
			s.firstUsed = true
			payload = s.first
		} else {
			_, data, err := s.conn.ReadMessage()
			if err != nil {
				return 0, err
			}
			payload, err = decodeBase64Frame(data)
			if err != nil {
				return 0, fmt.Errorf("%w: %v", e2ee.ErrHandshake, err)
			}
		}
		if len(payload) == 0 || len(payload) > 0xffff {
			return 0, fmt.Errorf("%w: invalid handshake frame length %d", e2ee.ErrHandshake, len(payload))
		}
		s.pending = make([]byte, 2+len(payload))
		binary.BigEndian.PutUint16(s.pending[:2], uint16(len(payload)))
		copy(s.pending[2:], payload)
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

// Write 去掉 e2ee 写入的两字节长度头，将原始握手消息 Base64 编码后发送。
func (s *wsHandshakeStream) Write(p []byte) (int, error) {
	if len(p) < 2 {
		return 0, io.ErrShortWrite
	}
	n := int(binary.BigEndian.Uint16(p[:2]))
	if n != len(p)-2 {
		return 0, fmt.Errorf("%w: unexpected handshake frame length %d", e2ee.ErrHandshake, n)
	}
	encoded := base64.StdEncoding.EncodeToString(p[2:])
	if err := s.conn.WriteMessage(websocket.TextMessage, []byte(encoded)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// respondNoise 使用主机静态密钥作为 Noise XX 响应方完成握手。
// 主机静态公钥会在第二条握手消息中加密暴露给客户端，供其与配对记录比对。
func (h *Hub) respondNoise(conn *websocket.Conn, firstFrame []byte) (*e2ee.Conn, error) {
	firstRaw, err := decodeBase64Frame(firstFrame)
	if err != nil {
		return nil, err
	}
	h.e2eeMu.RLock()
	key := h.hostKey
	h.e2eeMu.RUnlock()
	if key.PrivateKeyBytes() == nil {
		return nil, errors.New("e2ee: host key unavailable")
	}
	if err := conn.SetReadDeadline(time.Now().Add(e2eeHandshakeTimeout)); err != nil {
		return nil, err
	}
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	stream := &wsHandshakeStream{conn: conn, first: firstRaw}
	return e2ee.Respond(stream, key)
}

// acceptWS 预读首条 WebSocket 帧并决定使用加密还是明文通道。
// 加密模式返回的 first 为 nil；明文模式返回已预读的首帧内容。
func (h *Hub) acceptWS(conn *websocket.Conn) (*wsCodec, []byte, error) {
	_, first, err := conn.ReadMessage()
	if err != nil {
		return nil, nil, err
	}
	codec := &wsCodec{conn: conn}
	if isNoiseInitFrame(first) {
		enc, err := h.respondNoise(conn, first)
		if err != nil {
			return nil, nil, err
		}
		codec.enc = enc
		return codec, nil, nil
	}
	if h.RequireEncryption() {
		return nil, nil, errors.New("e2ee: encryption required")
	}
	return codec, first, nil
}
