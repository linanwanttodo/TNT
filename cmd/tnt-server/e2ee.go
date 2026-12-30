// 文件说明：提供服务端 E2EE 握手演示及路由注册，用于端到端验证 Noise 加密路径。
package main

import (
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"

	"github.com/linanwanttodo/TNT/internal/server/e2ee"
)

// e2eeDemoMaxMessage 限制演示消息的最大长度。
const e2eeDemoMaxMessage = 256

// e2eeDemoResult 是握手演示返回的统计信息，包括回声内容、公钥、握手消息数与字节数等。
type e2eeDemoResult struct {
	OK                 bool   `json:"ok"`
	Protocol           string `json:"protocol"`
	Echo               string `json:"echo"`
	InitiatorPublicKey string `json:"initiatorPublicKey"`
	ResponderPublicKey string `json:"responderPublicKey"`
	HandshakeMessages  int    `json:"handshakeMessages"`
	HandshakeBytes     int    `json:"handshakeBytes"`
	CiphertextBytes    int    `json:"ciphertextBytes"`
	InitiatorSendNonce uint64 `json:"initiatorSendNonce"`
	ResponderSendNonce uint64 `json:"responderSendNonce"`
}

// countingReadWriter 包装读写器并统计写入字节数。
type countingReadWriter struct {
	io.ReadWriter
	count int64
}

// Read 直接转发读取操作。
func (c *countingReadWriter) Read(p []byte) (int, error) {
	return c.ReadWriter.Read(p)
}

// Write 转发写入操作并原子累计已写入字节数。
func (c *countingReadWriter) Write(p []byte) (int, error) {
	n, err := c.ReadWriter.Write(p)
	atomic.AddInt64(&c.count, int64(n))
	return n, err
}

// total 返回当前累计写入的字节总数。
func (c *countingReadWriter) total() int {
	return int(atomic.LoadInt64(&c.count))
}

// runE2eeHandshakeDemo 在客户端与服务端之间完成一次完整的 Noise XX 握手，
// 然后往返传输一条加密回声消息；该函数供 /api/e2ee/handshake 演示接口使用，
// 用于端到端证明加密链路可用。
func runE2eeHandshakeDemo(plaintext []byte) (*e2eeDemoResult, error) {
	// 为客户端和服务端各生成一对静态密钥。
	clientKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	serverKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		return nil, err
	}

	// 使用内存管道连接双方，并用计数读写器统计线路字节数。
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	clientRW := &countingReadWriter{ReadWriter: clientConn}
	serverRW := &countingReadWriter{ReadWriter: serverConn}

	// 服务端在独立协程中响应握手、读出一条消息并原样回写。
	type serverResult struct {
		conn *e2ee.Conn
		err  error
	}
	serverCh := make(chan serverResult, 1)
	go func() {
		conn, err := e2ee.Respond(serverRW, serverKey)
		if err != nil {
			clientConn.Close()
			serverConn.Close()
			serverCh <- serverResult{err: err}
			return
		}
		payload, err := conn.ReadMessage(serverRW)
		if err != nil {
			clientConn.Close()
			serverConn.Close()
			serverCh <- serverResult{err: err}
			return
		}
		if err := conn.WriteMessage(serverRW, payload); err != nil {
			clientConn.Close()
			serverConn.Close()
			serverCh <- serverResult{err: err}
			return
		}
		serverCh <- serverResult{conn: conn}
	}()

	// 客户端发起握手，随后发送明文消息并读取回声。
	client, err := e2ee.Initiate(clientRW, clientKey)
	if err != nil {
		clientConn.Close()
		serverConn.Close()
		<-serverCh
		return nil, err
	}
	if err := client.WriteMessage(clientRW, plaintext); err != nil {
		clientConn.Close()
		serverConn.Close()
		<-serverCh
		return nil, err
	}
	echo, err := client.ReadMessage(clientRW)
	if err != nil {
		clientConn.Close()
		serverConn.Close()
		<-serverCh
		return nil, err
	}

	// 等待服务端完成，并校验回声内容与双方静态公钥是否一致。
	sr := <-serverCh
	if sr.err != nil {
		return nil, sr.err
	}
	if string(echo) != string(plaintext) {
		return nil, errors.New("e2ee demo: echo mismatch")
	}
	if client.RemoteStatic() != serverKey.Public || sr.conn.RemoteStatic() != clientKey.Public {
		return nil, errors.New("e2ee demo: static key mismatch")
	}

	// 记录发起方发送 nonce，并加密一条消息用于统计密文长度。
	initiatorSendNonce := client.SendNonce()
	ciphertext, err := client.Encrypt(plaintext)
	if err != nil {
		return nil, err
	}
	// 从总线路字节中扣除两条传输消息的封装开销，得到握手阶段字节数。
	totalWire := clientRW.total() + serverRW.total()
	transportWire := 2 * (4 + len(ciphertext))

	return &e2eeDemoResult{
		OK:                 true,
		Protocol:           e2ee.ProtocolName,
		Echo:               string(echo),
		InitiatorPublicKey: clientKey.Public.String(),
		ResponderPublicKey: serverKey.Public.String(),
		HandshakeMessages:  3,
		HandshakeBytes:     totalWire - transportWire,
		CiphertextBytes:    len(ciphertext),
		InitiatorSendNonce: initiatorSendNonce,
		ResponderSendNonce: sr.conn.SendNonce(),
	}, nil
}

// handleE2eeHandshake 处理 E2EE 握手演示请求，校验消息长度后执行握手并返回结果。
func handleE2eeHandshake(w http.ResponseWriter, r *http.Request) {
	// 仅允许 GET 请求。
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 取查询参数中的消息内容，缺省使用默认文本并限制最大长度。
	message := r.URL.Query().Get("message")
	if message == "" {
		message = "tnt e2ee echo"
	}
	if len(message) > e2eeDemoMaxMessage {
		writeErr(w, http.StatusBadRequest, "message too long")
		return
	}
	result, err := runE2eeHandshakeDemo([]byte(message))
	if err != nil {
		log.Println("e2ee demo handshake:", err)
		writeErr(w, http.StatusInternalServerError, "e2ee handshake failed")
		return
	}
	writeJSON(w, result)
}

// registerE2eeRoutes 注册 E2EE 相关的 HTTP 路由。
func registerE2eeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/e2ee/handshake", handleE2eeHandshake)
}
