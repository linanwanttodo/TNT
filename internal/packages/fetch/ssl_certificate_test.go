// SSL 证书处理集成测试：CA 组合、data URI、TLS 配置、缓存与错误场景。
//
// 来源：packages/fetch/src/ssl-certificate.test.ts
package fetch

import (
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func TestSSLCertificateHandling(t *testing.T) {
	t.Cleanup(func() { GetCertsCache().Clear() })

	t.Run("CA certificate handling", func(t *testing.T) {
		t.Run("handles custom CA bundle from file path", func(t *testing.T) {
			GetCertsCache().Clear()
			customCaCert := "-----BEGIN CERTIFICATE-----\nMIIDXTCCAkWgAwIBAgIJAKoK/heBjcOu\n-----END CERTIFICATE-----"
			caCertPath := filepath.Join(t.TempDir(), "ca-bundle.pem")
			os.WriteFile(caCertPath, []byte(customCaCert), 0o644)
			opts, err := GetAgentOptions(&config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: caCertPath},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !containsString(opts.CA, customCaCert) {
				t.Error("custom CA missing")
			}
		})

		t.Run("handles NODE_EXTRA_CA_CERTS environment variable", func(t *testing.T) {
			GetCertsCache().Clear()
			extra := "-----BEGIN CERTIFICATE-----\nEXTRA\n-----END CERTIFICATE-----"
			extraPath := filepath.Join(t.TempDir(), "extra-ca.crt")
			os.WriteFile(extraPath, []byte(extra), 0o644)
			t.Setenv("NODE_EXTRA_CA_CERTS", extraPath)
			opts, err := GetAgentOptions(nil)
			if err != nil {
				t.Fatal(err)
			}
			if !containsString(opts.CA, extra) {
				t.Error("extra CA missing")
			}
		})

		t.Run("combines NODE_EXTRA_CA_CERTS with custom CA bundle", func(t *testing.T) {
			GetCertsCache().Clear()
			dir := t.TempDir()
			extraCert := "-----BEGIN CERTIFICATE-----\nMIIDExtra\n-----END CERTIFICATE-----"
			customCert := "-----BEGIN CERTIFICATE-----\nMIIDCustom\n-----END CERTIFICATE-----"
			extraPath := filepath.Join(dir, "extra-ca.crt")
			customPath := filepath.Join(dir, "custom-ca.pem")
			os.WriteFile(extraPath, []byte(extraCert), 0o644)
			os.WriteFile(customPath, []byte(customCert), 0o644)
			t.Setenv("NODE_EXTRA_CA_CERTS", extraPath)
			opts, err := GetAgentOptions(&config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: customPath},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !containsString(opts.CA, extraCert) || !containsString(opts.CA, customCert) {
				t.Error("expected both extra and custom CA")
			}
		})
	})

	t.Run("data URI certificate handling", func(t *testing.T) {
		orig := "-----BEGIN CERTIFICATE-----\nMIIDData\n-----END CERTIFICATE-----"
		dataURI := "data:application/x-pem-file;base64," + base64.StdEncoding.EncodeToString([]byte(orig))
		got, err := GetCertificateContent(dataURI)
		if err != nil || got != orig {
			t.Errorf("base64 data URI failed: %q %v", got, err)
		}

		raw := "certificate with spaces and special chars: !@#$%^&*()"
		encoded := "data:text/plain," + url.QueryEscape(raw)
		got, err = GetCertificateContent(encoded)
		if err != nil || got != raw {
			t.Errorf("urlencoded data URI failed: %q %v", got, err)
		}
	})

	t.Run("SSL/TLS configuration", func(t *testing.T) {
		opts, _ := GetAgentOptions(&config_types.RequestOptions{VerifySsl: boolPtr(true)})
		if opts.RejectUnauthorized == nil || !*opts.RejectUnauthorized {
			t.Error("verifySsl true not respected")
		}
		opts, _ = GetAgentOptions(&config_types.RequestOptions{VerifySsl: boolPtr(false)})
		if opts.RejectUnauthorized == nil || *opts.RejectUnauthorized {
			t.Error("verifySsl false not respected")
		}

		v := 60.0
		opts, _ = GetAgentOptions(&config_types.RequestOptions{Timeout: &v})
		if opts.Timeout != 60000 {
			t.Errorf("timeout = %d, want 60000", opts.Timeout)
		}

		dir := t.TempDir()
		certPath := filepath.Join(dir, "client.crt")
		keyPath := filepath.Join(dir, "client.key")
		os.WriteFile(certPath, []byte("client-cert"), 0o644)
		os.WriteFile(keyPath, []byte("client-key"), 0o644)
		opts, err := GetAgentOptions(&config_types.RequestOptions{
			ClientCertificate: &config_types.ClientCertificateOptions{
				Cert: certPath, Key: keyPath, Passphrase: strPtr("test-passphrase"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.Cert != "client-cert" || opts.Key != "client-key" || opts.Passphrase != "test-passphrase" {
			t.Errorf("client cert mismatch: %+v", opts)
		}
	})

	t.Run("Certificate caching behavior", func(t *testing.T) {
		cache := GetCertsCache()
		cache.Clear()
		dir := t.TempDir()
		certPath := filepath.Join(dir, "cached-cert.pem")
		content := "-----BEGIN CERTIFICATE-----\nCachedCert\n-----END CERTIFICATE-----"
		os.WriteFile(certPath, []byte(content), 0o644)
		first, err := cache.GetCachedCustomCert(certPath)
		if err != nil || first != content {
			t.Fatalf("first read failed: %q %v", first, err)
		}
		os.WriteFile(certPath, []byte("-----BEGIN CERTIFICATE-----\nModifiedCert\n-----END CERTIFICATE-----"), 0o644)
		second, _ := cache.GetCachedCustomCert(certPath)
		if second != content {
			t.Error("cache should keep original content")
		}

		cache.Clear()
		newContent := "-----BEGIN CERTIFICATE-----\nNewCert\n-----END CERTIFICATE-----"
		os.WriteFile(certPath, []byte(newContent), 0o644)
		third, _ := cache.GetCachedCustomCert(certPath)
		if third != newContent {
			t.Error("cache should reload after clear")
		}
	})

	t.Run("Error handling scenarios", func(t *testing.T) {
		GetCertsCache().Clear()
		nonExistent := filepath.Join(t.TempDir(), "does-not-exist.pem")
		opts, err := GetAgentOptions(&config_types.RequestOptions{
			CABundlePath: &config_types.StringOrStrings{Value: nonExistent},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Windows 没有可读的 PEM 系统证书包文件，只在类 Unix 断言系统证书列表非空。
		if runtime.GOOS != "windows" && len(opts.CA) == 0 {
			t.Error("should still contain system certs")
		}

		emptyPath := filepath.Join(t.TempDir(), "empty-cert.pem")
		os.WriteFile(emptyPath, []byte(""), 0o644)
		if got, err := GetCertificateContent(emptyPath); err != nil || got != "" {
			t.Errorf("empty cert: %q %v", got, err)
		}

		for _, uri := range []string{"data:invalid-format", "data:"} {
			got, err := GetCertificateContent(uri)
			if err != nil {
				t.Errorf("malformed data URI %q should not throw: %v", uri, err)
			}
			_ = got
		}
		if _, err := GetCertificateContent("not-a-data-uri-at-all"); err == nil {
			t.Error("expected error for nonexistent file path")
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected not-exist error, got %v", err)
		}
	})

	t.Run("Real-world scenarios", func(t *testing.T) {
		dir := t.TempDir()
		bundle := "-----BEGIN CERTIFICATE-----\nMIIDRootCA\n-----END CERTIFICATE-----\n-----BEGIN CERTIFICATE-----\nMIIDIntermediateCA\n-----END CERTIFICATE-----"
		bundlePath := filepath.Join(dir, "ca-bundle.pem")
		os.WriteFile(bundlePath, []byte(bundle), 0o644)
		got, err := GetCertificateContent(bundlePath)
		if err != nil || got != bundle {
			t.Errorf("bundle read failed: %v", err)
		}

		for _, ext := range []string{".pem", ".crt", ".cer"} {
			p := filepath.Join(dir, "test-cert"+ext)
			os.WriteFile(p, []byte("CERT"), 0o644)
			if got, err := GetCertificateContent(p); err != nil || got != "CERT" {
				t.Errorf("extension %s failed: %q %v", ext, got, err)
			}
		}

		GetCertsCache().Clear()
		proxyCa := "-----BEGIN CERTIFICATE-----\nMIIDProxyCA\n-----END CERTIFICATE-----"
		proxyPath := filepath.Join(dir, "proxy-ca.pem")
		os.WriteFile(proxyPath, []byte(proxyCa), 0o644)
		opts, err := GetAgentOptions(&config_types.RequestOptions{
			CABundlePath: &config_types.StringOrStrings{Value: proxyPath},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !containsString(opts.CA, proxyCa) || !opts.KeepAlive {
			t.Error("proxy CA / keepAlive check failed")
		}
	})
}
