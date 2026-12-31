// 文件说明：测试 Hub 的 Noise XX 端到端加密通道、主机密钥持久化与强制加密设置。
package hub

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/e2ee"
)

// e2eeWSServer 启动仅挂载 /ws 的测试服务，由给定 Hub 处理加密连接。
func e2eeWSServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.ServeWS(conn)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// e2eeDial 建立到测试 Hub 的 WebSocket 连接。
func e2eeDial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// e2eeWSStream 在 WebSocket 文本帧之上模拟 internal/e2ee 所需的两字节大端长度帧。
type e2eeWSStream struct {
	conn    *websocket.Conn
	pending []byte
}

// Read 读取一条 Base64 帧并补上两字节长度头。
func (s *e2eeWSStream) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return 0, err
		}
		raw, err := decodeBase64Frame(data)
		if err != nil {
			return 0, err
		}
		s.pending = make([]byte, 2+len(raw))
		binary.BigEndian.PutUint16(s.pending[:2], uint16(len(raw)))
		copy(s.pending[2:], raw)
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

// Write 去掉两字节长度头，将握手消息 Base64 编码后作为文本帧发送。
func (s *e2eeWSStream) Write(p []byte) (int, error) {
	if len(p) < 2 {
		return 0, io.ErrShortWrite
	}
	n := int(binary.BigEndian.Uint16(p[:2]))
	if n != len(p)-2 {
		return 0, io.ErrShortWrite
	}
	if err := s.conn.WriteMessage(websocket.TextMessage, []byte(base64.StdEncoding.EncodeToString(p[2:]))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// writeEncryptedJSON 将 JSON 明文加密并 Base64 编码后作为文本帧发送。
func writeEncryptedJSON(t *testing.T, conn *websocket.Conn, sess *e2ee.Conn, v any) {
	t.Helper()
	plain, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	ciphertext, err := sess.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(base64.StdEncoding.EncodeToString(ciphertext))); err != nil {
		t.Fatalf("write encrypted frame: %v", err)
	}
}

// readEncryptedJSON 读取一条 Base64 密文帧并解密到目标结构。
func readEncryptedJSON(t *testing.T, conn *websocket.Conn, sess *e2ee.Conn, out any) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read encrypted frame: %v", err)
	}
	raw, err := decodeBase64Frame(data)
	if err != nil {
		t.Fatalf("decode base64 frame: %v", err)
	}
	plain, err := sess.Decrypt(raw)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if out != nil {
		if err := json.Unmarshal(plain, out); err != nil {
			t.Fatalf("unmarshal %q: %v", plain, err)
		}
	}
}

// e2eeResponse 是测试中解析的 JSON-RPC 响应。
type e2eeResponse struct {
	ID     *int64         `json:"id"`
	Result map[string]any `json:"result"`
	Error  map[string]any `json:"error"`
}

// TestHubE2EENoiseHandshakeAndEncryptedTransport 验证主机作为响应方完成 Noise XX 握手，
// 主机公钥与配对公钥一致，并且双向 Base64 密文帧可连续收发。
func TestHubE2EENoiseHandshakeAndEncryptedTransport(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	srv := e2eeWSServer(t, h)
	conn := e2eeDial(t, srv)

	clientKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	sess, err := e2ee.Initiate(&e2eeWSStream{conn: conn}, clientKey)
	if err != nil {
		t.Fatalf("Initiator handshake: %v", err)
	}
	if sess.RemoteStatic() != h.HostPublicKey() {
		t.Fatalf("主机公钥不匹配: got %s, want %s", sess.RemoteStatic(), h.HostPublicKey())
	}

	// 连续发送两条加密请求，验证双向 nonce 计数持续同步。
	for i := int64(1); i <= 2; i++ {
		writeEncryptedJSON(t, conn, sess, map[string]any{
			"jsonrpc": "2.0", "id": i, "method": "ping",
		})
		var resp e2eeResponse
		readEncryptedJSON(t, conn, sess, &resp)
		if resp.ID == nil || *resp.ID != i {
			t.Fatalf("响应 ID = %v, 期望 %d", resp.ID, i)
		}
		if resp.Error != nil {
			t.Fatalf("ping 返回错误: %v", resp.Error)
		}
	}
}

// TestHubE2EESettingsPersistPerMachine 验证主机密钥与强制加密设置按数据目录持久化。
func TestHubE2EESettingsPersistPerMachine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	pub := h.HostPublicKey()
	if pub == (e2ee.PublicKey{}) {
		t.Fatal("未生成主机 Noise 公钥")
	}
	status := h.E2EEStatus()
	if status.Protocol != e2ee.ProtocolName || status.HostPublicKey != pub.String() {
		t.Fatalf("E2EEStatus = %+v", status)
	}
	if status.RequireEncryption || h.RequireEncryption() {
		t.Fatal("新机器默认不应强制加密")
	}
	if err := h.SetRequireEncryption(true); err != nil {
		t.Fatalf("SetRequireEncryption: %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, e2eeStoreFile))
	if err != nil {
		t.Fatalf("stat e2ee settings: %v", err)
	}
	// Windows 没有 POSIX 权限位，只在类 Unix 平台校验 0600。
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("e2ee.json 权限 = %o, 期望 600", perm)
		}
	}

	h2 := newTestHubRaw(t)
	if h2.HostPublicKey() != pub {
		t.Fatalf("重启后主机公钥变化: got %s, want %s", h2.HostPublicKey(), pub)
	}
	if !h2.RequireEncryption() {
		t.Fatal("重启后强制加密设置未保留")
	}
}

// assertEncryptedPingOK 通过 Noise XX 握手后发送一条加密 ping，验证加密通道可用。
func assertEncryptedPingOK(t *testing.T, srv *httptest.Server) {
	t.Helper()
	conn := e2eeDial(t, srv)
	clientKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	sess, err := e2ee.Initiate(&e2eeWSStream{conn: conn}, clientKey)
	if err != nil {
		t.Fatalf("Initiator handshake: %v", err)
	}
	writeEncryptedJSON(t, conn, sess, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping",
	})
	var resp e2eeResponse
	readEncryptedJSON(t, conn, sess, &resp)
	if resp.ID == nil || *resp.ID != 1 || resp.Error != nil {
		t.Fatalf("加密 ping 响应异常: %+v", resp)
	}
}

// assertPlaintextRejected 验证明文连接被 Hub 拒绝且读不到任何响应。
func assertPlaintextRejected(t *testing.T, srv *httptest.Server) {
	t.Helper()
	conn := e2eeDial(t, srv)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); err != nil {
		t.Fatalf("write plaintext: %v", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("强制加密下明文连接仍然收到响应")
	}
}

// TestHubRequireEncryptionRejectsPlaintext 验证强制加密开启后拒绝明文连接，但加密握手仍可用。
func TestHubRequireEncryptionRejectsPlaintext(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	h := newTestHubRaw(t)
	if err := h.SetRequireEncryption(true); err != nil {
		t.Fatalf("SetRequireEncryption: %v", err)
	}
	srv := e2eeWSServer(t, h)

	assertPlaintextRejected(t, srv)

	// 同一设置下，正确的 Noise XX 握手与加密 ping 仍应正常工作。
	assertEncryptedPingOK(t, srv)
}

// TestHubRequireEncryptionEnvForcesPlaintextRejection 验证 BAREZEN_REQUIRE_ENCRYPTION=1
// 可在部署层强制加密：即使持久化开关为关闭，明文连接也会被拒绝，且无法被运行时关闭。
func TestHubRequireEncryptionEnvForcesPlaintextRejection(t *testing.T) {
	t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REQUIRE_ENCRYPTION", "1")
	h := newTestHubRaw(t)
	if !h.RequireEncryption() || !h.E2EEStatus().RequireEncryption {
		t.Fatal("BAREZEN_REQUIRE_ENCRYPTION=1 应强制开启加密")
	}
	// 运行时尝试关闭持久化开关也不能覆盖环境变量强制。
	if err := h.SetRequireEncryption(false); err != nil {
		t.Fatalf("SetRequireEncryption: %v", err)
	}
	if !h.RequireEncryption() {
		t.Fatal("环境变量强制加密不应被 SetRequireEncryption(false) 关闭")
	}
	srv := e2eeWSServer(t, h)
	assertPlaintextRejected(t, srv)
	assertEncryptedPingOK(t, srv)
}

// TestHubRequireEncryptionEnvParsing 验证环境变量真值解析与 E2EEStatus 输出保持一致。
func TestHubRequireEncryptionEnvParsing(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"", false},
		{"0", false},
		{"false", false},
		{"no", false},
		{"off", false},
		{"1", true},
		{"true", true},
		{"yes", true},
		{"on", true},
		{" TRUE ", true},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("BAREZEN_DATA_DIR", t.TempDir())
			t.Setenv("BAREZEN_ACP_CMD", "")
			t.Setenv("BAREZEN_REQUIRE_ENCRYPTION", tc.value)
			h := newTestHubRaw(t)
			if h.RequireEncryption() != tc.want {
				t.Fatalf("RequireEncryption() = %v, 期望 %v", h.RequireEncryption(), tc.want)
			}
			if h.E2EEStatus().RequireEncryption != tc.want {
				t.Fatalf("E2EEStatus().RequireEncryption = %v, 期望 %v", h.E2EEStatus().RequireEncryption, tc.want)
			}
		})
	}
}

// TestHubRequireEncryptionEnvNotPersisted 验证环境变量强制不会写入 e2ee.json，
// 去掉环境变量后恢复为机器持久化设置。
func TestHubRequireEncryptionEnvNotPersisted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REQUIRE_ENCRYPTION", "true")
	h := newTestHubRaw(t)
	if !h.RequireEncryption() {
		t.Fatal("环境变量应强制开启加密")
	}
	if err := h.SetRequireEncryption(false); err != nil {
		t.Fatalf("SetRequireEncryption: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, e2eeStoreFile))
	if err != nil {
		t.Fatalf("read e2ee.json: %v", err)
	}
	var st e2eeSettings
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("unmarshal e2ee.json: %v", err)
	}
	if st.RequireEncryption {
		t.Fatal("环境变量强制不应写入 e2ee.json 的 requireEncryption")
	}

	t.Setenv("BAREZEN_REQUIRE_ENCRYPTION", "")
	h2 := newTestHubRaw(t)
	if h2.RequireEncryption() {
		t.Fatal("移除环境变量后应恢复为持久化的关闭状态")
	}
}

// TestHubE2EEKeyStorageFormat 验证 e2ee.json 以 Base64 保存 32 字节 X25519 私钥，
// 且可由该私钥重建出与配对接口一致的主机公钥。
func TestHubE2EEKeyStorageFormat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Setenv("BAREZEN_ACP_CMD", "")
	t.Setenv("BAREZEN_REQUIRE_ENCRYPTION", "")
	h := newTestHubRaw(t)
	data, err := os.ReadFile(filepath.Join(dir, e2eeStoreFile))
	if err != nil {
		t.Fatalf("read e2ee.json: %v", err)
	}
	var st e2eeSettings
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("unmarshal e2ee.json: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(st.PrivateKey)
	if err != nil {
		t.Fatalf("privateKey 不是标准 Base64: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("privateKey 长度 = %d, 期望 32", len(raw))
	}
	kp, err := e2ee.KeyPairFromPrivateBytes(raw)
	if err != nil {
		t.Fatalf("KeyPairFromPrivateBytes: %v", err)
	}
	if kp.Public != h.HostPublicKey() {
		t.Fatalf("私钥重建公钥 = %s, 期望 %s", kp.Public, h.HostPublicKey())
	}
}
