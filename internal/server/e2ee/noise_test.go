// 文件说明：测试 Noise 握手与加密传输的正确性、篡改检测、密钥编码及 nonce 耗尽保护。
package e2ee

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net"
	"testing"
	"time"
)

// handshakeResult 保存握手的连接与错误结果。
type handshakeResult struct {
	conn *Conn
	err  error
}

// flipWriter 在指定写入次数时翻转最后一个字节，用于模拟握手篡改。
type flipWriter struct {
	io.ReadWriter
	writes int
	flipAt int
}

// Write 在达到指定次数时篡改数据末尾比特，其余情况直接转发。
func (f *flipWriter) Write(p []byte) (int, error) {
	f.writes++
	if f.writes == f.flipAt && len(p) > 0 {
		tampered := append([]byte(nil), p...)
		tampered[len(tampered)-1] ^= 0x01
		_, err := f.ReadWriter.Write(tampered)
		return len(p), err
	}
	return f.ReadWriter.Write(p)
}

// mustKeyPair 生成密钥对，失败时使测试失败。
func mustKeyPair(t *testing.T) KeyPair {
	t.Helper()
	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	return kp
}

// handshakePair 通过内存管道在双方之间执行握手，可选包装读写器以注入篡改。
func handshakePair(t *testing.T, initLocal, respLocal KeyPair, wrapInit, wrapResp func(io.ReadWriter) io.ReadWriter) (*Conn, *Conn, error, error) {
	t.Helper()
	initConn, respConn := net.Pipe()
	defer initConn.Close()
	defer respConn.Close()

	var initRW, respRW io.ReadWriter = initConn, respConn
	if wrapInit != nil {
		initRW = wrapInit(initRW)
	}
	if wrapResp != nil {
		respRW = wrapResp(respRW)
	}

	// 响应方在独立协程中完成握手并对接通道。
	respCh := make(chan handshakeResult, 1)
	go func() {
		conn, err := Respond(respRW, respLocal)
		if err != nil {
			initConn.Close()
			respConn.Close()
		}
		respCh <- handshakeResult{conn, err}
	}()

	initC, initErr := Initiate(initRW, initLocal)
	if initErr != nil {
		initConn.Close()
		respConn.Close()
	}
	select {
	case r := <-respCh:
		return initC, r.conn, initErr, r.err
	case <-time.After(3 * time.Second):
		t.Fatal("handshake timed out")
		return nil, nil, nil, nil
	}
}

// TestHandshakeAndTransport 验证握手后的静态公钥、双向加解密与 nonce 递增。
func TestHandshakeAndTransport(t *testing.T) {
	initLocal := mustKeyPair(t)
	respLocal := mustKeyPair(t)

	initConn, respConn, initErr, respErr := handshakePair(t, initLocal, respLocal, nil, nil)
	if initErr != nil || respErr != nil {
		t.Fatalf("handshake errors: initiator=%v responder=%v", initErr, respErr)
	}
	if initConn.RemoteStatic() != respLocal.Public {
		t.Fatalf("initiator remote static = %s, want %s", initConn.RemoteStatic(), respLocal.Public)
	}
	if respConn.RemoteStatic() != initLocal.Public {
		t.Fatalf("responder remote static = %s, want %s", respConn.RemoteStatic(), initLocal.Public)
	}

	// 依次加密空消息与较长载荷，验证密文长度与解密结果一致。
	msgs := [][]byte{
		[]byte("hello responder"),
		{},
		bytes.Repeat([]byte("relay payload "), 128),
	}
	for _, plain := range msgs {
		startInit := initConn.SendNonce()
		ct, err := initConn.Encrypt(plain)
		if err != nil {
			t.Fatalf("initiator Encrypt: %v", err)
		}
		if len(ct) != len(plain)+tagSize {
			t.Fatalf("ciphertext length = %d, want %d", len(ct), len(plain)+tagSize)
		}
		if initConn.SendNonce() != startInit+1 {
			t.Fatalf("initiator send nonce = %d, want %d", initConn.SendNonce(), startInit+1)
		}
		got, err := respConn.Decrypt(ct)
		if err != nil {
			t.Fatalf("responder Decrypt: %v", err)
		}
		if !bytes.Equal(got, plain) {
			t.Fatalf("responder plaintext = %q, want %q", got, plain)
		}
	}

	reply := []byte("relay reply")
	ct, err := respConn.Encrypt(reply)
	if err != nil {
		t.Fatalf("responder Encrypt: %v", err)
	}
	got, err := initConn.Decrypt(ct)
	if err != nil {
		t.Fatalf("initiator Decrypt: %v", err)
	}
	if !bytes.Equal(got, reply) {
		t.Fatalf("initiator plaintext = %q, want %q", got, reply)
	}

	// 相同明文的两次加密不得产生相同密文。
	first, err := initConn.Encrypt([]byte("same"))
	if err != nil {
		t.Fatalf("Encrypt first: %v", err)
	}
	second, err := initConn.Encrypt([]byte("same"))
	if err != nil {
		t.Fatalf("Encrypt second: %v", err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("two encryptions with identical plaintext produced identical ciphertext")
	}
}

// TestFramedMessagesRoundTrip 验证带长度帧的加密消息读写往返一致性。
func TestFramedMessagesRoundTrip(t *testing.T) {
	initLocal := mustKeyPair(t)
	respLocal := mustKeyPair(t)
	initConn, respConn, initErr, respErr := handshakePair(t, initLocal, respLocal, nil, nil)
	if initErr != nil || respErr != nil {
		t.Fatalf("handshake errors: initiator=%v responder=%v", initErr, respErr)
	}

	var wire bytes.Buffer
	want := []byte("framed relay frame")
	if err := initConn.WriteMessage(&wire, want); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
	got, err := respConn.ReadMessage(&wire)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("ReadMessage = %q, want %q", got, want)
	}
}

// TestTransportTamperDetection 验证密文篡改、截断与重放均被拒绝且不影响原始密文解密。
func TestTransportTamperDetection(t *testing.T) {
	initLocal := mustKeyPair(t)
	respLocal := mustKeyPair(t)
	initConn, respConn, initErr, respErr := handshakePair(t, initLocal, respLocal, nil, nil)
	if initErr != nil || respErr != nil {
		t.Fatalf("handshake errors: initiator=%v responder=%v", initErr, respErr)
	}

	ct, err := initConn.Encrypt([]byte("authentic payload"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// 篡改密文中间字节并确认解密失败且接收 nonce 不前进。
	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)/2] ^= 0x80
	if _, err := respConn.Decrypt(tampered); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered ciphertext error = %v, want ErrDecrypt", err)
	}
	if respConn.RecvNonce() != 0 {
		t.Fatalf("recv nonce advanced on failed decrypt: %d", respConn.RecvNonce())
	}

	truncated := ct[:len(ct)-1]
	if _, err := respConn.Decrypt(truncated); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("truncated ciphertext error = %v, want ErrDecrypt", err)
	}

	got, err := respConn.Decrypt(ct)
	if err != nil {
		t.Fatalf("original ciphertext failed after rejected tamper: %v", err)
	}
	if string(got) != "authentic payload" {
		t.Fatalf("plaintext = %q", got)
	}
	if _, err := respConn.Decrypt(ct); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("replayed ciphertext error = %v, want ErrDecrypt", err)
	}
}

// TestHandshakeTamperRejected 验证握手任一消息被篡改时双方返回 ErrHandshake。
func TestHandshakeTamperRejected(t *testing.T) {
	initLocal := mustKeyPair(t)
	respLocal := mustKeyPair(t)

	// 分别篡改发起方首条消息、响应方消息与发起方末条消息。
	cases := []struct {
		name     string
		wrapInit func(io.ReadWriter) io.ReadWriter
		wrapResp func(io.ReadWriter) io.ReadWriter
	}{
		{
			name:     "initiator first message",
			wrapInit: func(rw io.ReadWriter) io.ReadWriter { return &flipWriter{ReadWriter: rw, flipAt: 1} },
		},
		{
			name:     "responder message",
			wrapResp: func(rw io.ReadWriter) io.ReadWriter { return &flipWriter{ReadWriter: rw, flipAt: 1} },
		},
		{
			name:     "initiator final message",
			wrapInit: func(rw io.ReadWriter) io.ReadWriter { return &flipWriter{ReadWriter: rw, flipAt: 2} },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initConn, respConn, initErr, respErr := handshakePair(t, initLocal, respLocal, tc.wrapInit, tc.wrapResp)
			if initErr == nil && respErr == nil {
				t.Fatalf("tampered handshake succeeded: initiator conn=%v responder conn=%v", initConn != nil, respConn != nil)
			}
			if initErr != nil && !errors.Is(initErr, ErrHandshake) {
				t.Fatalf("initiator error = %v, want ErrHandshake", initErr)
			}
			if respErr != nil && !errors.Is(respErr, ErrHandshake) {
				t.Fatalf("responder error = %v, want ErrHandshake", respErr)
			}
		})
	}
}

// TestKeyPairAndPublicKeyEncoding 验证公钥编解码、非法输入拒绝及 RFC 7748 测试向量。
func TestKeyPairAndPublicKeyEncoding(t *testing.T) {
	kp := mustKeyPair(t)
	parsed, err := ParsePublicKey(kp.Public.String())
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	if parsed != kp.Public {
		t.Fatalf("parsed public key mismatch")
	}
	if _, err := ParsePublicKey("not-a-key"); err == nil {
		t.Fatal("ParsePublicKey accepted invalid input")
	}
	if _, err := ParsePublicKey("AAAA"); err == nil {
		t.Fatal("ParsePublicKey accepted short key")
	}

	// 使用 RFC 7748 第 6.1 节测试向量验证密钥派生与共享密钥计算。
	alicePriv, _ := hex.DecodeString("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
	alicePubWant, _ := hex.DecodeString("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")
	bobPub, _ := hex.DecodeString("de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
	sharedWant, _ := hex.DecodeString("4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742")

	alice, err := KeyPairFromPrivateBytes(alicePriv)
	if err != nil {
		t.Fatalf("KeyPairFromPrivateBytes: %v", err)
	}
	if !bytes.Equal(alice.Public[:], alicePubWant) {
		t.Fatalf("alice public = %x, want %x", alice.Public[:], alicePubWant)
	}
	shared, err := dh(alice.private, bobPub)
	if err != nil {
		t.Fatalf("dh: %v", err)
	}
	if !bytes.Equal(shared, sharedWant) {
		t.Fatalf("shared secret = %x, want %x", shared, sharedWant)
	}
}

// TestNonceExhaustion 验证发送或接收 nonce 达到上限时返回 ErrNonceExhausted。
func TestNonceExhaustion(t *testing.T) {
	initLocal := mustKeyPair(t)
	respLocal := mustKeyPair(t)
	initConn, respConn, initErr, respErr := handshakePair(t, initLocal, respLocal, nil, nil)
	if initErr != nil || respErr != nil {
		t.Fatalf("handshake errors: initiator=%v responder=%v", initErr, respErr)
	}
	initConn.send.n = math.MaxUint64
	if _, err := initConn.Encrypt([]byte("x")); !errors.Is(err, ErrNonceExhausted) {
		t.Fatalf("Encrypt error = %v, want ErrNonceExhausted", err)
	}
	respConn.recv.n = math.MaxUint64
	if _, err := respConn.Decrypt([]byte("x")); !errors.Is(err, ErrNonceExhausted) {
		t.Fatalf("Decrypt error = %v, want ErrNonceExhausted", err)
	}
}
