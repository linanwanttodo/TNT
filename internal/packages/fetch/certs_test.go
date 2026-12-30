// 证书读取与缓存测试：data URI 解码、文件读取、缓存命中与清空。
//
// 来源：packages/fetch/src/certs.test.ts
package fetch

import (
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestGetCertificateContent(t *testing.T) {
	testCert := "-----BEGIN CERTIFICATE-----\nMIIC...\n-----END CERTIFICATE-----"

	t.Run("decodes base64 data URI", func(t *testing.T) {
		dataURI := "data:application/x-pem-file;base64," + base64.StdEncoding.EncodeToString([]byte(testCert))
		got, err := GetCertificateContent(dataURI)
		if err != nil {
			t.Fatal(err)
		}
		if got != testCert {
			t.Errorf("got %q, want %q", got, testCert)
		}
	})

	t.Run("decodes URL-encoded data URI", func(t *testing.T) {
		dataURI := "data:text/plain," + url.QueryEscape(testCert)
		got, err := GetCertificateContent(dataURI)
		if err != nil {
			t.Fatal(err)
		}
		if got != testCert {
			t.Errorf("got %q, want %q", got, testCert)
		}
	})

	t.Run("handles plain text data URI", func(t *testing.T) {
		got, err := GetCertificateContent("data:text/plain,simple-cert-content")
		if err != nil {
			t.Fatal(err)
		}
		if got != "simple-cert-content" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("reads file when input is a file path", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "cert.pem")
		expectedContent := "-----BEGIN CERTIFICATE-----\nfile content\n-----END CERTIFICATE-----"
		if err := os.WriteFile(filePath, []byte(expectedContent), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := GetCertificateContent(filePath)
		if err != nil {
			t.Fatal(err)
		}
		if got != expectedContent {
			t.Errorf("got %q", got)
		}
	})

	t.Run("handles different media types", func(t *testing.T) {
		testData := "certificate-data"
		dataURI := "data:application/x-x509-ca-cert;base64," + base64.StdEncoding.EncodeToString([]byte(testData))
		got, err := GetCertificateContent(dataURI)
		if err != nil || got != testData {
			t.Errorf("got %q err %v", got, err)
		}
	})

	t.Run("handles data URI without media type", func(t *testing.T) {
		testData := "simple-data"
		dataURI := "data:;base64," + base64.StdEncoding.EncodeToString([]byte(testData))
		got, err := GetCertificateContent(dataURI)
		if err != nil || got != testData {
			t.Errorf("got %q err %v", got, err)
		}
	})

	t.Run("handles relative file paths", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile("ca.pem", []byte("certificate from relative path"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := GetCertificateContent("./ca.pem")
		if err != nil || got != "certificate from relative path" {
			t.Errorf("got %q err %v", got, err)
		}
	})

	t.Run("handles data URI with special characters in URL encoding", func(t *testing.T) {
		raw := "cert with spaces and special chars: !@#$%"
		dataURI := "data:text/plain," + url.QueryEscape(raw)
		got, err := GetCertificateContent(dataURI)
		if err != nil || got != raw {
			t.Errorf("got %q err %v", got, err)
		}
	})
}

func TestCertsCache(t *testing.T) {
	t.Run("caches and returns certificate content", func(t *testing.T) {
		cache := GetCertsCache()
		cache.Clear()
		dir := t.TempDir()
		filePath := filepath.Join(dir, "custom.pem")
		content := "custom cert content"
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		first, err := cache.GetCachedCustomCert(filePath)
		if err != nil || first != content {
			t.Fatalf("first read: %q %v", first, err)
		}
		// 修改磁盘内容后仍应返回缓存值
		if err := os.WriteFile(filePath, []byte("modified"), 0o644); err != nil {
			t.Fatal(err)
		}
		second, err := cache.GetCachedCustomCert(filePath)
		if err != nil || second != content {
			t.Fatalf("cached read: %q %v", second, err)
		}
	})

	t.Run("returns all cached custom certs", func(t *testing.T) {
		cache := GetCertsCache()
		cache.Clear()
		dir := t.TempDir()
		p1 := filepath.Join(dir, "cert1.pem")
		p2 := filepath.Join(dir, "cert2.pem")
		os.WriteFile(p1, []byte("content of cert1"), 0o644)
		os.WriteFile(p2, []byte("content of cert2"), 0o644)
		certs := cache.GetAllCachedCustomCerts([]string{p1, p2})
		if len(certs) != 2 || certs[0] != "content of cert1" || certs[1] != "content of cert2" {
			t.Errorf("got %v", certs)
		}
	})

	t.Run("getCa combines fixed and custom CA", func(t *testing.T) {
		cache := GetCertsCache()
		cache.Clear()
		cache.fixedCa = []string{"fixed CA cert"}
		cache.initialized = true
		dir := t.TempDir()
		p := filepath.Join(dir, "custom.pem")
		os.WriteFile(p, []byte("custom cert content"), 0o644)
		ca := cache.GetCa(&[]string{p})
		if len(ca) != 2 || ca[0] != "fixed CA cert" || ca[1] != "custom cert content" {
			t.Errorf("got %v", ca)
		}
	})

	t.Run("clear resets custom certs and initialized flag", func(t *testing.T) {
		cache := GetCertsCache()
		cache.customCerts["key"] = "value"
		cache.initialized = true
		cache.fixedCa = []string{"test"}
		cache.Clear()
		if len(cache.customCerts) != 0 || cache.initialized || len(cache.fixedCa) != 0 {
			t.Errorf("cache not cleared: %+v", cache)
		}
	})
}
