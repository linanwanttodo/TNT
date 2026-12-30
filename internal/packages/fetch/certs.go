// Package fetch 是 TS 侧 packages/fetch 的 Go 移植：带代理、重定向与证书缓存的 HTTP 客户端。
// 本文件负责证书内容读取与 CA/客户端证书缓存。
//
// 来源：packages/fetch/src/certs.ts
package fetch

import (
	"encoding/base64"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
)

// GlobalAgentCA 对应 Node https globalAgent.options.ca：
// 以二进制（IS_BINARY）运行时额外并入的根证书列表。
var GlobalAgentCA []string

// GetCertificateContent 从文件路径或 data URI 中读取证书内容。
func GetCertificateContent(input string) (string, error) {
	if strings.HasPrefix(input, "data:") {
		// 解析 data:[<mediatype>][;base64],<data>
		header, data, _ := strings.Cut(input, ",")
		if strings.Contains(header, "base64") {
			decoded, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				// 容忍 URL 安全的 base64 变体
				decoded, err = base64.URLEncoding.DecodeString(data)
				if err != nil {
					return "", err
				}
			}
			return string(decoded), nil
		}
		decoded, err := url.QueryUnescape(data)
		if err != nil {
			return "", err
		}
		return decoded, nil
	}
	// 否则当作文件路径读取
	content, err := os.ReadFile(input)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// CertsCache 是证书缓存单例：固定根证书懒加载，自定义证书按路径缓存。
type CertsCache struct {
	mu          sync.Mutex
	fixedCa     []string
	initialized bool
	customCerts map[string]string
}

var (
	certsCacheOnce     sync.Once
	certsCacheInstance *CertsCache
)

// GetCertsCache 返回全局证书缓存单例。
func GetCertsCache() *CertsCache {
	certsCacheOnce.Do(func() {
		certsCacheInstance = &CertsCache{customCerts: map[string]string{}}
	})
	return certsCacheInstance
}

// FixedCa 返回系统根证书 + 二进制内嵌 CA + NODE_EXTRA_CA_CERTS，首次调用后缓存。
func (c *CertsCache) FixedCa() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.initialized {
		return c.fixedCa
	}

	globalCerts := []string{}
	if os.Getenv("IS_BINARY") != "" {
		globalCerts = append(globalCerts, GlobalAgentCA...)
	}

	extraCerts := []string{}
	if extra := os.Getenv("NODE_EXTRA_CA_CERTS"); extra != "" {
		content, err := os.ReadFile(extra)
		if err == nil {
			extraCerts = append(extraCerts, string(content))
		} else if os.Getenv("VERBOSE_FETCH") != "" {
			log.Printf("Error reading NODE_EXTRA_CA_CERTS file: %s", extra)
		}
	}

	all := append([]string{}, systemRootCertificates()...)
	all = append(all, globalCerts...)
	all = append(all, extraCerts...)

	seen := map[string]struct{}{}
	deduped := make([]string, 0, len(all))
	for _, cert := range all {
		if _, ok := seen[cert]; ok {
			continue
		}
		seen[cert] = struct{}{}
		deduped = append(deduped, cert)
	}

	c.fixedCa = deduped
	c.initialized = true
	return c.fixedCa
}

// systemRootCertificates 读取系统根证书包并拆成 PEM 字符串，
// 对应 Node 的 tls.rootCertificates。
func systemRootCertificates() []string {
	paths := []string{}
	if env := os.Getenv("SSL_CERT_FILE"); env != "" {
		paths = append(paths, env)
	}
	paths = append(paths,
		"/etc/ssl/certs/ca-certificates.crt",
		"/etc/pki/tls/certs/ca-bundle.crt",
		"/etc/ssl/cert.pem",
		"/usr/local/etc/openssl/cert.pem",
	)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		return splitPEMCertificates(string(data))
	}
	return nil
}

// splitPEMCertificates 把证书包拆成独立的 PEM 块。
func splitPEMCertificates(bundle string) []string {
	const begin = "-----BEGIN CERTIFICATE-----"
	const end = "-----END CERTIFICATE-----"
	certs := []string{}
	rest := bundle
	for {
		start := strings.Index(rest, begin)
		if start < 0 {
			break
		}
		stopRel := strings.Index(rest[start:], end)
		if stopRel < 0 {
			break
		}
		stop := start + stopRel + len(end)
		certs = append(certs, rest[start:stop])
		rest = rest[stop:]
	}
	return certs
}

// GetCachedCustomCert 按路径读取并缓存自定义证书内容。
func (c *CertsCache) GetCachedCustomCert(path string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if content, ok := c.customCerts[path]; ok {
		return content, nil
	}
	certContent, err := GetCertificateContent(path)
	if err != nil {
		return "", err
	}
	c.customCerts[path] = certContent
	return certContent, nil
}

// GetAllCachedCustomCerts 批量读取自定义证书；单个失败只记录（VERBOSE_FETCH）不中断。
func (c *CertsCache) GetAllCachedCustomCerts(caBundlePath []string) []string {
	certs := []string{}
	for _, path := range caBundlePath {
		certContent, err := c.GetCachedCustomCert(path)
		if err == nil {
			if certContent != "" {
				certs = append(certs, certContent)
			} else if os.Getenv("VERBOSE_FETCH") != "" {
				log.Printf("Empty certificate found at %s", path)
			}
		} else if os.Getenv("VERBOSE_FETCH") != "" {
			log.Printf("Error loading custom certificate from %s: %v", path, err)
		}
	}
	return certs
}

// GetCa 返回固定根证书加自定义 CA 证书；未提供路径时只返回固定根证书。
func (c *CertsCache) GetCa(caBundlePath *[]string) []string {
	if caBundlePath == nil || len(*caBundlePath) == 0 {
		return c.FixedCa()
	}
	customCerts := c.GetAllCachedCustomCerts(*caBundlePath)
	return append(append([]string{}, c.FixedCa()...), customCerts...)
}

// Clear 清空自定义证书缓存并重置固定根证书。
func (c *CertsCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.customCerts = map[string]string{}
	c.initialized = false
	c.fixedCa = nil
	return nil
}
