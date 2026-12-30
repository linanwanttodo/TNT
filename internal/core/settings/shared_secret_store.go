// 共享密钥存储：所有入口共用的 $secret 后端，AES-256-GCM 加密后写入
// <globalDir>/secrets/<sha256(name)>.bin（0600），主密钥为同目录 .master-key（0600）。
// 文件名是哈希，名称不会泄漏或逃逸目录；权限每次访问都重新收紧。
//
// 来源：core/settings/sharedSecretStore.ts
package settings

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	secretsDirMode   = 0o700
	secretsFileMode  = 0o600
	masterKeyFile    = ".master-key"
	maxSecretNameLen = 512
	maxSecretValLen  = 64 * 1024
)

// SharedSecretStore 是同步的 $secret 存储。
type SharedSecretStore interface {
	SecretStorePort
	Store(name, value string) error
	Delete(name string)
}

var errSecretStoreSymlink = errors.New("Refusing to use the shared secret store: a path inside it is a symbolic link.")

func isWindowsPlatform() bool {
	return runtime.GOOS == "windows"
}

func tightenPerm(target string, mode os.FileMode) {
	if isWindowsPlatform() {
		return
	}
	// 无法 chmod 的文件系统（如某些网络挂载）不能阻断密钥访问。
	_ = os.Chmod(target, mode)
}

func assertNotSymlink(target string) error {
	info, err := os.Lstat(target)
	if err != nil {
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errSecretStoreSymlink
	}
	return nil
}

func validateSecretName(name string) error {
	if len(name) == 0 || len(name) > maxSecretNameLen || strings.ContainsRune(name, 0) {
		return errors.New("Invalid secret name.")
	}
	return nil
}

// SharedSecretsDir 返回共享密钥目录。
func SharedSecretsDir(globalDir string) string {
	return filepath.Join(globalDir, "secrets")
}

type sharedSecretEnvelope struct {
	V    int    `json:"v"`
	IV   string `json:"iv"`
	Tag  string `json:"tag"`
	Data string `json:"data"`
}

// CreateSharedSecretStore 打开（按需创建）共享密钥存储。
func CreateSharedSecretStore(globalDir string) SharedSecretStore {
	dir := SharedSecretsDir(globalDir)

	ensureDir := func() error {
		if err := assertNotSymlink(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, secretsDirMode); err != nil {
			return err
		}
		if err := assertNotSymlink(dir); err != nil {
			return err
		}
		tightenPerm(dir, secretsDirMode)
		return nil
	}

	fileFor := func(name string) (string, error) {
		if err := validateSecretName(name); err != nil {
			return "", err
		}
		sum := sha256Hex([]byte(name))
		return filepath.Join(dir, sum+".bin"), nil
	}

	readKey := func(keyPath string) ([]byte, bool) {
		raw, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, false
		}
		tightenPerm(keyPath, secretsFileMode)
		key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(key) != 32 {
			return nil, false
		}
		return key, true
	}

	masterKey := func(create bool) ([]byte, bool) {
		keyPath := filepath.Join(dir, masterKeyFile)
		if err := assertNotSymlink(keyPath); err != nil {
			return nil, false
		}
		if existing, ok := readKey(keyPath); ok {
			return existing, true
		}
		if !create {
			return nil, false
		}
		if err := ensureDir(); err != nil {
			return nil, false
		}
		key := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			return nil, false
		}
		tmp := keyPath + ".tmp-" + fmt.Sprint(os.Getpid()) + "-" + randomSecretHex(6)
		// 先把完整密钥写进临时文件，再用硬链接原子发布，避免读者看到 0 字节文件。
		fd, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, secretsFileMode)
		if err != nil {
			return nil, false
		}
		writeErr := writeAll(fd, []byte(hex.EncodeToString(key)))
		if writeErr == nil {
			_ = fd.Sync()
		}
		_ = fd.Close()
		if writeErr != nil {
			_ = os.Remove(tmp)
			return nil, false
		}
		linkErr := os.Link(tmp, keyPath)
		if linkErr != nil && !os.IsExist(linkErr) {
			_ = os.Remove(tmp)
			return nil, false
		}
		tightenPerm(keyPath, secretsFileMode)
		_ = os.Remove(tmp)
		for attempt := 0; attempt < 20; attempt++ {
			if resolved, ok := readKey(keyPath); ok {
				return resolved, true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return nil, false
	}

	writeAtomically := func(target, contents string) error {
		if err := assertNotSymlink(target); err != nil {
			return err
		}
		tmp := target + ".tmp-" + fmt.Sprint(os.Getpid()) + "-" + randomSecretHex(6)
		fd, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, secretsFileMode)
		if err != nil {
			return err
		}
		writeErr := writeAll(fd, []byte(contents))
		if writeErr == nil {
			_ = fd.Sync()
		}
		_ = fd.Close()
		if writeErr != nil {
			_ = os.Remove(tmp)
			return writeErr
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		tightenPerm(target, secretsFileMode)
		return nil
	}

	return &sharedSecretStore{
		get: func(name string) (string, bool) {
			target, err := fileFor(name)
			if err != nil {
				return "", false
			}
			if assertNotSymlink(dir) != nil || assertNotSymlink(target) != nil {
				return "", false
			}
			if _, err := os.Stat(target); err != nil {
				return "", false
			}
			tightenPerm(dir, secretsDirMode)
			tightenPerm(target, secretsFileMode)
			key, ok := masterKey(false)
			if !ok {
				return "", false
			}
			raw, err := os.ReadFile(target)
			if err != nil {
				return "", false
			}
			var envelope sharedSecretEnvelope
			if err := json.Unmarshal(raw, &envelope); err != nil {
				return "", false
			}
			if envelope.V != 1 {
				return "", false
			}
			block, err := aes.NewCipher(key)
			if err != nil {
				return "", false
			}
			gcm, err := cipher.NewGCM(block)
			if err != nil {
				return "", false
			}
			iv, err := base64.StdEncoding.DecodeString(envelope.IV)
			if err != nil {
				return "", false
			}
			tag, err := base64.StdEncoding.DecodeString(envelope.Tag)
			if err != nil {
				return "", false
			}
			data, err := base64.StdEncoding.DecodeString(envelope.Data)
			if err != nil {
				return "", false
			}
			ciphertext := append(append([]byte{}, data...), tag...)
			plain, err := gcm.Open(nil, iv, ciphertext, nil)
			if err != nil {
				return "", false
			}
			if len(plain) == 0 {
				return "", false
			}
			return string(plain), true
		},
		store: func(name, value string) error {
			target, err := fileFor(name)
			if err != nil {
				return err
			}
			if len(value) == 0 || len(value) > maxSecretValLen {
				return errors.New("Invalid secret value.")
			}
			if err := ensureDir(); err != nil {
				return err
			}
			key, ok := masterKey(true)
			if !ok {
				return errors.New("Could not open the shared secret store.")
			}
			iv := make([]byte, 12)
			if _, err := io.ReadFull(rand.Reader, iv); err != nil {
				return errors.New("Could not create the shared secret store key.")
			}
			block, err := aes.NewCipher(key)
			if err != nil {
				return err
			}
			gcm, err := cipher.NewGCM(block)
			if err != nil {
				return err
			}
			sealed := gcm.Seal(nil, iv, []byte(value), nil)
			tag := sealed[len(sealed)-gcm.Overhead():]
			data := sealed[:len(sealed)-gcm.Overhead()]
			payload, err := json.Marshal(sharedSecretEnvelope{
				V:    1,
				IV:   base64.StdEncoding.EncodeToString(iv),
				Tag:  base64.StdEncoding.EncodeToString(tag),
				Data: base64.StdEncoding.EncodeToString(data),
			})
			if err != nil {
				return err
			}
			return writeAtomically(target, string(payload))
		},
		delete: func(name string) {
			target, err := fileFor(name)
			if err != nil {
				return
			}
			if assertNotSymlink(target) != nil {
				return
			}
			// 删除不存在的密钥是 no-op（回滚路径依赖它）。
			_ = os.Remove(target)
		},
	}
}

type sharedSecretStore struct {
	get    func(name string) (string, bool)
	store  func(name, value string) error
	delete func(name string)
}

func (s *sharedSecretStore) Get(name string) (string, bool) { return s.get(name) }
func (s *sharedSecretStore) Store(name, value string) error { return s.store(name, value) }
func (s *sharedSecretStore) Delete(name string)             { s.delete(name) }

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func randomSecretHex(n int) string {
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "000000"
	}
	return hex.EncodeToString(buf)
}

func writeAll(file *os.File, data []byte) error {
	for len(data) > 0 {
		written, err := file.Write(data)
		if err != nil {
			return err
		}
		data = data[written:]
	}
	return nil
}
