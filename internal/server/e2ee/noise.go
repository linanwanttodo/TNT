// 文件说明：为经过中继的 TNT 流量实现 Noise XX 握手与传输加密算法。
// 线路协议为 Noise_XX_25519_ChaChaPoly_SHA256：
//
//	-> e
//	<- e, ee, s, es
//	-> s, se
//
// 握手消息前缀为两字节大端长度。握手完成后双方共享两个 ChaCha20-Poly1305
// 加密状态并各自维护独立的 nonce 计数器：发起方使用第一个密钥加密、第二个密钥解密，
// 响应方则相反。
package e2ee

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	// ProtocolName 标识线路使用的 Noise 协议变体。
	ProtocolName = "Noise_XX_25519_ChaChaPoly_SHA256"

	keySize           = 32
	tagSize           = 16
	handshakeFrameMax = 4096
	transportFrameMax = 1 << 20
)

var (
	// ErrHandshake 表示握手消息格式错误或认证失败。
	ErrHandshake = errors.New("e2ee: handshake failed")
	// ErrDecrypt 表示密文认证失败。
	ErrDecrypt = errors.New("e2ee: decryption failed")
	// ErrNonceExhausted 表示某个方向的 nonce 计数器已达上限。
	ErrNonceExhausted = errors.New("e2ee: nonce exhausted")
	// ErrMessageTooLarge 表示传输帧超过大小上限。
	ErrMessageTooLarge = errors.New("e2ee: message too large")
)

// PublicKey 是原始的 X25519 公钥。
type PublicKey [keySize]byte

// String 返回配对接口使用的标准 base64 编码字符串。
func (k PublicKey) String() string {
	return base64.StdEncoding.EncodeToString(k[:])
}

// ParsePublicKey 解码 base64 编码的 X25519 公钥，校验长度为 32 字节。
func ParsePublicKey(s string) (PublicKey, error) {
	var k PublicKey
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(s)
	}
	if err != nil {
		return k, fmt.Errorf("e2ee: decode public key: %w", err)
	}
	if len(raw) != keySize {
		return k, fmt.Errorf("e2ee: public key is %d bytes, want %d", len(raw), keySize)
	}
	copy(k[:], raw)
	return k, nil
}

// KeyPair 保存一对 X25519 静态密钥。
type KeyPair struct {
	Public  PublicKey
	private *ecdh.PrivateKey
}

// GenerateKeyPair 生成一对新的 X25519 密钥。
func GenerateKeyPair() (KeyPair, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	var pub PublicKey
	copy(pub[:], priv.PublicKey().Bytes())
	return KeyPair{Public: pub, private: priv}, nil
}

// KeyPairFromPrivateBytes 根据原始 32 字节私钥标量重建密钥对。
func KeyPairFromPrivateBytes(raw []byte) (KeyPair, error) {
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return KeyPair{}, err
	}
	var pub PublicKey
	copy(pub[:], priv.PublicKey().Bytes())
	return KeyPair{Public: pub, private: priv}, nil
}

// PrivateKeyBytes 返回原始私钥标量的副本。
func (k KeyPair) PrivateKeyBytes() []byte {
	if k.private == nil {
		return nil
	}
	return append([]byte(nil), k.private.Bytes()...)
}

// dh 执行 X25519 密钥协商，输入无效或协商失败时返回 ErrHandshake。
func dh(priv *ecdh.PrivateKey, pub []byte) ([]byte, error) {
	if priv == nil {
		return nil, ErrHandshake
	}
	peer, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	secret, err := priv.ECDH(peer)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	return secret, nil
}

// hmacSHA256 计算 HMAC-SHA256 摘要。
func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

// hkdf2 使用 HKDF-SHA256（info 为空）从盐值与输入密钥材料派生两个 32 字节输出。
func hkdf2(salt, ikm []byte) (t1, t2 []byte) {
	prk := hmacSHA256(salt, ikm)
	t1 = hmacSHA256(prk, []byte{0x01})
	t2 = hmacSHA256(prk, append(append([]byte(nil), t1...), 0x02))
	return t1, t2
}

// nonceBytes 将 64 位计数器编码为 12 字节 ChaCha20-Poly1305 nonce（前 4 字节为零）。
func nonceBytes(n uint64) [12]byte {
	var nonce [12]byte
	binary.LittleEndian.PutUint64(nonce[4:], n)
	return nonce
}

// aeadEncrypt 使用给定密钥和 nonce 对明文进行 ChaCha20-Poly1305 加密并附加关联数据。
func aeadEncrypt(key []byte, n uint64, ad, plaintext []byte) ([]byte, error) {
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	nonce := nonceBytes(n)
	out := make([]byte, 0, len(plaintext)+tagSize)
	return aead.Seal(out, nonce[:], plaintext, ad), nil
}

// aeadDecrypt 校验并解密 ChaCha20-Poly1305 密文，认证失败返回 ErrDecrypt。
func aeadDecrypt(key []byte, n uint64, ad, ciphertext []byte) ([]byte, error) {
	if len(ciphertext) < tagSize {
		return nil, ErrDecrypt
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	nonce := nonceBytes(n)
	plain, err := aead.Open(nil, nonce[:], ciphertext, ad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// symmetricState 保存 Noise 对称状态：链式哈希、链式密钥、临时密钥、nonce 与是否已启用密钥。
type symmetricState struct {
	h      [sha256.Size]byte
	ck     [sha256.Size]byte
	k      [keySize]byte
	hasKey bool
	n      uint64
}

// newSymmetricState 按协议名初始化握手哈希与链式密钥。
func newSymmetricState() symmetricState {
	var s symmetricState
	name := []byte(ProtocolName)
	if len(name) <= sha256.Size {
		copy(s.h[:], name)
	} else {
		s.h = sha256.Sum256(name)
	}
	s.ck = s.h
	return s
}

// mixHash 将数据混入握手哈希。
func (s *symmetricState) mixHash(data []byte) {
	hash := sha256.New()
	hash.Write(s.h[:])
	hash.Write(data)
	copy(s.h[:], hash.Sum(nil))
}

// mixKey 使用输入密钥材料更新链式密钥与临时密钥，并重置 nonce。
func (s *symmetricState) mixKey(ikm []byte) {
	t1, t2 := hkdf2(s.ck[:], ikm)
	copy(s.ck[:], t1)
	copy(s.k[:], t2)
	s.hasKey = true
	s.n = 0
}

// encryptAndHash 在已启用密钥时加密数据，否则按原样输出，并将结果混入哈希。
func (s *symmetricState) encryptAndHash(plaintext []byte) ([]byte, error) {
	var out []byte
	if s.hasKey {
		if s.n == math.MaxUint64 {
			return nil, ErrNonceExhausted
		}
		ciphertext, err := aeadEncrypt(s.k[:], s.n, s.h[:], plaintext)
		if err != nil {
			return nil, err
		}
		out = ciphertext
		s.n++
	} else {
		out = append([]byte(nil), plaintext...)
	}
	s.mixHash(out)
	return out, nil
}

// decryptAndHash 在已启用密钥时解密数据，否则按原样输出，并将密文混入哈希。
func (s *symmetricState) decryptAndHash(ciphertext []byte) ([]byte, error) {
	var out []byte
	if s.hasKey {
		if s.n == math.MaxUint64 {
			return nil, ErrNonceExhausted
		}
		plaintext, err := aeadDecrypt(s.k[:], s.n, s.h[:], ciphertext)
		if err != nil {
			return nil, err
		}
		out = plaintext
		s.n++
	} else {
		out = append([]byte(nil), ciphertext...)
	}
	s.mixHash(ciphertext)
	return out, nil
}

// Handshake 在给定的读写器上执行 Noise XX 握手流程。
type Handshake struct {
	rw           io.ReadWriter
	local        KeyPair
	initiator    bool
	sym          symmetricState
	eph          *ecdh.PrivateKey
	remoteStatic PublicKey
}

// NewHandshake 使用给定静态密钥对准备一次 XX 握手；发起方负责发送第一条消息。
func NewHandshake(rw io.ReadWriter, local KeyPair, initiator bool) *Handshake {
	return &Handshake{
		rw:        rw,
		local:     local,
		initiator: initiator,
		sym:       newSymmetricState(),
	}
}

// Initiate 执行 XX 握手的发起方流程，并返回可用的传输连接。
func Initiate(rw io.ReadWriter, local KeyPair) (*Conn, error) {
	return NewHandshake(rw, local, true).Run()
}

// Respond 执行 XX 握手的响应方流程，并返回可用的传输连接。
func Respond(rw io.ReadWriter, local KeyPair) (*Conn, error) {
	return NewHandshake(rw, local, false).Run()
}

// RemoteStatic 返回握手过程中获知的对方静态公钥。
func (h *Handshake) RemoteStatic() PublicKey {
	return h.remoteStatic
}

// Run 执行三阶段握手消息交换并返回传输加密连接。
func (h *Handshake) Run() (*Conn, error) {
	if h.local.private == nil {
		return nil, fmt.Errorf("%w: no local key pair", ErrHandshake)
	}
	if h.initiator {
		return h.runInitiator()
	}
	return h.runResponder()
}

// sendHandshakeMessage 为握手消息添加两字节大端长度前缀并写出。
func (h *Handshake) sendHandshakeMessage(msg []byte) error {
	if len(msg) > handshakeFrameMax {
		return fmt.Errorf("%w: message too large", ErrHandshake)
	}
	frame := make([]byte, 2+len(msg))
	binary.BigEndian.PutUint16(frame[:2], uint16(len(msg)))
	copy(frame[2:], msg)
	if _, err := h.rw.Write(frame); err != nil {
		return fmt.Errorf("%w: write: %v", ErrHandshake, err)
	}
	return nil
}

// readHandshakeMessage 读取并校验握手消息长度前缀与内容。
func (h *Handshake) readHandshakeMessage() ([]byte, error) {
	var header [2]byte
	if _, err := io.ReadFull(h.rw, header[:]); err != nil {
		return nil, fmt.Errorf("%w: read: %v", ErrHandshake, err)
	}
	n := int(binary.BigEndian.Uint16(header[:]))
	if n == 0 || n > handshakeFrameMax {
		return nil, fmt.Errorf("%w: invalid frame length %d", ErrHandshake, n)
	}
	msg := make([]byte, n)
	if _, err := io.ReadFull(h.rw, msg); err != nil {
		return nil, fmt.Errorf("%w: read: %v", ErrHandshake, err)
	}
	return msg, nil
}

// runInitiator 执行发起方握手：发送临时公钥，处理响应方临时公钥与静态公钥，并发送自身静态公钥。
func (h *Handshake) runInitiator() (*Conn, error) {
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	h.eph = eph
	msg1 := append([]byte(nil), eph.PublicKey().Bytes()...)
	h.sym.mixHash(msg1)
	if err := h.sendHandshakeMessage(msg1); err != nil {
		return nil, err
	}

	msg2, err := h.readHandshakeMessage()
	if err != nil {
		return nil, err
	}
	if len(msg2) != keySize+keySize+tagSize {
		return nil, fmt.Errorf("%w: responder message has length %d", ErrHandshake, len(msg2))
	}
	remoteEphemeral := msg2[:keySize]
	encryptedStatic := msg2[keySize:]
	h.sym.mixHash(remoteEphemeral)

	ee, err := dh(eph, remoteEphemeral)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(ee)

	staticPlain, err := h.sym.decryptAndHash(encryptedStatic)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	if len(staticPlain) != keySize {
		return nil, fmt.Errorf("%w: invalid static key length %d", ErrHandshake, len(staticPlain))
	}
	copy(h.remoteStatic[:], staticPlain)

	es, err := dh(eph, staticPlain)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(es)

	encryptedStaticOut, err := h.sym.encryptAndHash(h.local.Public[:])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	if err := h.sendHandshakeMessage(encryptedStaticOut); err != nil {
		return nil, err
	}

	se, err := dh(h.local.private, remoteEphemeral)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(se)
	return h.split(true)
}

// runResponder 执行响应方握手：读取发起方临时公钥，发送临时公钥与静态公钥，最后解密发起方静态公钥。
func (h *Handshake) runResponder() (*Conn, error) {
	msg1, err := h.readHandshakeMessage()
	if err != nil {
		return nil, err
	}
	if len(msg1) != keySize {
		return nil, fmt.Errorf("%w: initiator message has length %d", ErrHandshake, len(msg1))
	}
	remoteEphemeral := msg1
	h.sym.mixHash(remoteEphemeral)

	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	h.eph = eph
	localEphemeral := append([]byte(nil), eph.PublicKey().Bytes()...)
	h.sym.mixHash(localEphemeral)

	ee, err := dh(eph, remoteEphemeral)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(ee)

	encryptedStatic, err := h.sym.encryptAndHash(h.local.Public[:])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	msg2 := make([]byte, 0, len(localEphemeral)+len(encryptedStatic))
	msg2 = append(msg2, localEphemeral...)
	msg2 = append(msg2, encryptedStatic...)
	if err := h.sendHandshakeMessage(msg2); err != nil {
		return nil, err
	}

	es, err := dh(h.local.private, remoteEphemeral)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(es)

	msg3, err := h.readHandshakeMessage()
	if err != nil {
		return nil, err
	}
	if len(msg3) != keySize+tagSize {
		return nil, fmt.Errorf("%w: initiator static message has length %d", ErrHandshake, len(msg3))
	}
	staticPlain, err := h.sym.decryptAndHash(msg3)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHandshake, err)
	}
	if len(staticPlain) != keySize {
		return nil, fmt.Errorf("%w: invalid static key length %d", ErrHandshake, len(staticPlain))
	}
	copy(h.remoteStatic[:], staticPlain)

	se, err := dh(eph, staticPlain)
	if err != nil {
		return nil, err
	}
	h.sym.mixKey(se)
	return h.split(false)
}

// split 从链式密钥派生两个方向的传输密钥，并按角色分配发送与接收密钥。
func (h *Handshake) split(initiator bool) (*Conn, error) {
	if !h.sym.hasKey {
		return nil, fmt.Errorf("%w: cannot split without key", ErrHandshake)
	}
	k1, k2 := hkdf2(h.sym.ck[:], nil)
	conn := &Conn{remoteStatic: h.remoteStatic}
	if initiator {
		copy(conn.send.k[:], k1)
		copy(conn.recv.k[:], k2)
	} else {
		copy(conn.send.k[:], k2)
		copy(conn.recv.k[:], k1)
	}
	return conn, nil
}

// cipherState 保存单个方向的传输密钥与 nonce 计数器。
type cipherState struct {
	k [keySize]byte
	n uint64
}

// Conn 表示握手完成后双方之间的加密传输连接。
type Conn struct {
	send         cipherState
	recv         cipherState
	remoteStatic PublicKey
}

// RemoteStatic 返回经过握手认证的对方静态公钥。
func (c *Conn) RemoteStatic() PublicKey {
	return c.remoteStatic
}

// SendNonce 返回下一条发出消息将使用的 nonce 计数器。
func (c *Conn) SendNonce() uint64 {
	return c.send.n
}

// RecvNonce 返回下一条接收消息期望的 nonce 计数器。
func (c *Conn) RecvNonce() uint64 {
	return c.recv.n
}

// Encrypt 使用下一个发送 nonce 加密明文并递增计数器。
func (c *Conn) Encrypt(plaintext []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("e2ee: nil connection")
	}
	if c.send.n == math.MaxUint64 {
		return nil, ErrNonceExhausted
	}
	ciphertext, err := aeadEncrypt(c.send.k[:], c.send.n, nil, plaintext)
	if err != nil {
		return nil, err
	}
	c.send.n++
	return ciphertext, nil
}

// Decrypt 使用下一个期望的接收 nonce 解密密文，仅在认证成功时递增计数器。
func (c *Conn) Decrypt(ciphertext []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("e2ee: nil connection")
	}
	if c.recv.n == math.MaxUint64 {
		return nil, ErrNonceExhausted
	}
	plaintext, err := aeadDecrypt(c.recv.k[:], c.recv.n, nil, ciphertext)
	if err != nil {
		return nil, err
	}
	c.recv.n++
	return plaintext, nil
}

// WriteMessage 加密明文并添加四字节大端长度前缀后写出。
func (c *Conn) WriteMessage(w io.Writer, plaintext []byte) error {
	ciphertext, err := c.Encrypt(plaintext)
	if err != nil {
		return err
	}
	if len(ciphertext) > transportFrameMax {
		return ErrMessageTooLarge
	}
	frame := make([]byte, 4+len(ciphertext))
	binary.BigEndian.PutUint32(frame[:4], uint32(len(ciphertext)))
	copy(frame[4:], ciphertext)
	_, err = w.Write(frame)
	return err
}

// ReadMessage 读取一条带长度前缀的加密消息并解密。
func (c *Conn) ReadMessage(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(header[:])
	if n == 0 || n > transportFrameMax {
		return nil, ErrMessageTooLarge
	}
	ciphertext := make([]byte, n)
	if _, err := io.ReadFull(r, ciphertext); err != nil {
		return nil, err
	}
	return c.Decrypt(ciphertext)
}
