// getAgentOptions 测试：默认值、超时、SSL 开关、CA 路径、客户端证书与环境变量。
//
// 来源：packages/fetch/src/getAgentOptions.test.ts
package fetch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func writeTempCert(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGetAgentOptions(t *testing.T) {
	t.Run("returns basic configuration with default values", func(t *testing.T) {
		GetCertsCache().Clear()
		opts, err := GetAgentOptions(nil)
		if err != nil {
			t.Fatal(err)
		}
		if opts.Timeout != 7200000 || opts.SessionTimeout != 7200000 {
			t.Errorf("timeout = %d/%d, want 7200000", opts.Timeout, opts.SessionTimeout)
		}
		if !opts.KeepAlive {
			t.Error("keepAlive should be true")
		}
		// Windows 没有可读的 PEM 系统证书包文件，CA 列表为空；TLS 仍使用 x509.SystemCertPool。
		if runtime.GOOS != "windows" {
			if len(opts.CA) == 0 {
				t.Fatal("expected CA certs")
			}
			found := false
			for _, cert := range opts.CA {
				if strings.Contains(cert, "CERTIFICATE") {
					found = true
					break
				}
			}
			if !found {
				t.Error("expected at least one PEM certificate")
			}
		}
	})

	t.Run("respects custom timeout", func(t *testing.T) {
		opts, err := GetAgentOptions(&config_types.RequestOptions{Timeout: func() *float64 { v := 300.0; return &v }()})
		if err != nil {
			t.Fatal(err)
		}
		if opts.Timeout != 300000 || opts.SessionTimeout != 300000 {
			t.Errorf("timeout = %d/%d, want 300000", opts.Timeout, opts.SessionTimeout)
		}
	})

	t.Run("uses verifySsl setting", func(t *testing.T) {
		opts, err := GetAgentOptions(&config_types.RequestOptions{VerifySsl: boolPtr(true)})
		if err != nil {
			t.Fatal(err)
		}
		if opts.RejectUnauthorized == nil || !*opts.RejectUnauthorized {
			t.Error("expected rejectUnauthorized true")
		}
		opts, err = GetAgentOptions(&config_types.RequestOptions{VerifySsl: boolPtr(false)})
		if err != nil {
			t.Fatal(err)
		}
		if opts.RejectUnauthorized == nil || *opts.RejectUnauthorized {
			t.Error("expected rejectUnauthorized false")
		}
	})

	t.Run("incorporates custom CA bundle paths", func(t *testing.T) {
		GetCertsCache().Clear()
		dir := t.TempDir()
		caContent := "-----BEGIN CERTIFICATE-----\nMIIDtTCCAp2gAwIBAgIJAMcuSp7chAYdMA==\n-----END CERTIFICATE-----"
		caPath := writeTempCert(t, dir, "ca-bundle.pem", caContent)

		opts, err := GetAgentOptions(&config_types.RequestOptions{
			CABundlePath: &config_types.StringOrStrings{Value: caPath},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !containsString(opts.CA, caContent) {
			t.Error("custom CA not included")
		}

		c1 := "-----BEGIN CERTIFICATE-----\nABC\n-----END CERTIFICATE-----"
		c2 := "-----BEGIN CERTIFICATE-----\nDEF\n-----END CERTIFICATE-----"
		p1 := writeTempCert(t, dir, "ca1.pem", c1)
		p2 := writeTempCert(t, dir, "ca2.pem", c2)
		opts, err = GetAgentOptions(&config_types.RequestOptions{
			CABundlePath: &config_types.StringOrStrings{List: []string{p1, p2}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !containsString(opts.CA, c1) || !containsString(opts.CA, c2) {
			t.Error("multiple custom CAs not included")
		}
	})

	t.Run("includes global certs when running as binary", func(t *testing.T) {
		GetCertsCache().Clear()
		original := GlobalAgentCA
		GlobalAgentCA = []string{"global-cert-1", "global-cert-2"}
		defer func() { GlobalAgentCA = original }()
		t.Setenv("IS_BINARY", "true")
		opts, err := GetAgentOptions(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !containsString(opts.CA, "global-cert-1") || !containsString(opts.CA, "global-cert-2") {
			t.Error("global certs not included")
		}
	})

	t.Run("handles client certificate configuration", func(t *testing.T) {
		dir := t.TempDir()
		certPath := writeTempCert(t, dir, "client.cert", "client-cert-content")
		keyPath := writeTempCert(t, dir, "client.key", "client-key-content")
		opts, err := GetAgentOptions(&config_types.RequestOptions{
			ClientCertificate: &config_types.ClientCertificateOptions{
				Cert:       certPath,
				Key:        keyPath,
				Passphrase: strPtr("secret-passphrase"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.Cert != "client-cert-content" || opts.Key != "client-key-content" || opts.Passphrase != "secret-passphrase" {
			t.Errorf("unexpected client cert options: %+v", opts)
		}
	})

	t.Run("handles client certificate without passphrase", func(t *testing.T) {
		dir := t.TempDir()
		certPath := writeTempCert(t, dir, "client2.cert", "client-cert-2")
		keyPath := writeTempCert(t, dir, "client2.key", "client-key-2")
		opts, err := GetAgentOptions(&config_types.RequestOptions{
			ClientCertificate: &config_types.ClientCertificateOptions{Cert: certPath, Key: keyPath},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.Passphrase != "" {
			t.Errorf("passphrase = %q, want empty", opts.Passphrase)
		}
	})

	t.Run("reads NODE_EXTRA_CA_CERTS", func(t *testing.T) {
		GetCertsCache().Clear()
		dir := t.TempDir()
		extra := "-----BEGIN CERTIFICATE-----\nEXTRA_CERT\n-----END CERTIFICATE-----"
		extraPath := writeTempCert(t, dir, "extra-cert.cert", extra)
		if containsString(GetCertsCache().FixedCa(), extra) {
			t.Fatal("extra cert unexpectedly present before env set")
		}
		GetCertsCache().Clear()
		t.Setenv("NODE_EXTRA_CA_CERTS", extraPath)
		if !containsString(GetCertsCache().FixedCa(), extra) {
			t.Error("extra cert not included")
		}
	})
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
