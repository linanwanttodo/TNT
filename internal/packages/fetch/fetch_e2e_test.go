// 端到端测试：HTTP 基础请求、请求选项合并、自签 HTTPS 证书校验与错误处理。
//
// 来源：packages/fetch/src/fetch.e2e.test.ts
package fetch

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func startE2EHTTPServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"message": "Hello from HTTP server", "method": r.Method})
	})
	mux.HandleFunc("/headers", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"headers": r.Header})
	})
	mux.HandleFunc("/body", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"body": string(body), "headers": r.Header})
	})
	mux.HandleFunc("/status/404", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(404)
		io.WriteString(w, "Not Found")
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// generateSelfSignedCertificate 生成自签证书（CN/SAN 为 localhost 与 127.0.0.1），返回证书与私钥路径。
func generateSelfSignedCertificate(t *testing.T, dir, name string) (certPath, keyPath string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:   "localhost",
			Organization: []string{"Test"},
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	certPath = filepath.Join(dir, name+".crt")
	keyPath = filepath.Join(dir, name+".key")
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

type tlsServer struct {
	server   *httptest.Server
	url      string
	certPath string
	keyPath  string
}

func startE2EHTTPSServer(t *testing.T) tlsServer {
	t.Helper()
	dir := t.TempDir()
	certPath, keyPath := generateSelfSignedCertificate(t, dir, "server")
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/secure" {
			json.NewEncoder(w).Encode(map[string]any{"message": "Hello from HTTPS server", "secure": true})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"headers": r.Header})
	}))
	// 用刚生成的证书之一启动 TLS 服务
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return tlsServer{server: server, url: server.URL, certPath: certPath, keyPath: keyPath}
}

func TestFetchwithRequestOptionsE2E(t *testing.T) {
	t.Run("HTTP requests", func(t *testing.T) {
		t.Run("should make basic HTTP GET request", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/json", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			var data map[string]string
			json.NewDecoder(resp.Body).Decode(&data)
			if data["message"] != "Hello from HTTP server" || data["method"] != "GET" {
				t.Errorf("got %v", data)
			}
		})

		t.Run("should make HTTP POST request with body", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/json", &RequestInit{
				Method:  "POST",
				Body:    `{"test":"data"}`,
				Headers: map[string]string{"Content-Type": "application/json"},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var data map[string]string
			json.NewDecoder(resp.Body).Decode(&data)
			if data["method"] != "POST" {
				t.Errorf("method = %s", data["method"])
			}
		})

		t.Run("should handle custom headers", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/headers", &RequestInit{Headers: map[string]string{"X-Custom-Header": "test-value"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var data struct {
				Headers map[string][]string `json:"headers"`
			}
			json.NewDecoder(resp.Body).Decode(&data)
			if firstHeader(data.Headers, "x-custom-header") != "test-value" {
				t.Errorf("headers = %v", data.Headers)
			}
		})

		t.Run("should handle error responses", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/status/404", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 404 || resp.StatusCode < 400 {
				t.Errorf("status = %d", resp.StatusCode)
			}
		})
	})

	t.Run("Request options integration", func(t *testing.T) {
		t.Run("should merge extra body properties", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/body", &RequestInit{
				Method:  "POST",
				Body:    `{"original":"data"}`,
				Headers: map[string]string{"Content-Type": "application/json"},
			}, &config_types.RequestOptions{ExtraBodyProperties: map[string]any{"extra": "property"}})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var data struct {
				Body string `json:"body"`
			}
			json.NewDecoder(resp.Body).Decode(&data)
			var body map[string]any
			if err := json.Unmarshal([]byte(data.Body), &body); err != nil {
				t.Fatal(err)
			}
			if body["original"] != "data" || body["extra"] != "property" {
				t.Errorf("body = %v", body)
			}
		})

		t.Run("should handle RequestOptions headers", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/headers", &RequestInit{}, &config_types.RequestOptions{
				Headers: map[string]string{"X-Request-Options-Header": "from-request-options"},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var data struct {
				Headers map[string][]string `json:"headers"`
			}
			json.NewDecoder(resp.Body).Decode(&data)
			if firstHeader(data.Headers, "x-request-options-header") != "from-request-options" {
				t.Errorf("headers = %v", data.Headers)
			}
		})

		t.Run("should merge headers from init and requestOptions", func(t *testing.T) {
			server := startE2EHTTPServer(t)
			resp, err := FetchwithRequestOptions(server.URL+"/headers", &RequestInit{
				Headers: map[string]string{"X-Init-Header": "from-init"},
			}, &config_types.RequestOptions{
				Headers: map[string]string{"X-Request-Options-Header": "from-request-options"},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var data struct {
				Headers map[string][]string `json:"headers"`
			}
			json.NewDecoder(resp.Body).Decode(&data)
			if firstHeader(data.Headers, "x-init-header") != "from-init" ||
				firstHeader(data.Headers, "x-request-options-header") != "from-request-options" {
				t.Errorf("headers = %v", data.Headers)
			}
		})
	})

	t.Run("Certificate handling - Enterprise scenarios", func(t *testing.T) {
		t.Run("should REJECT self-signed certificates when SSL verification is enabled", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			_, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{VerifySsl: boolPtr(true)})
			if err == nil {
				t.Error("expected certificate verification error")
			}
		})

		t.Run("should ACCEPT self-signed certificates when SSL verification is disabled", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			resp, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{VerifySsl: boolPtr(false)})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			var data map[string]any
			json.NewDecoder(resp.Body).Decode(&data)
			if data["secure"] != true {
				t.Errorf("got %v", data)
			}
		})

		t.Run("should ACCEPT self-signed certificates with custom CA bundle", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			resp, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: srv.certPath},
				VerifySsl:    boolPtr(true),
			})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			var data map[string]any
			json.NewDecoder(resp.Body).Decode(&data)
			if data["secure"] != true {
				t.Errorf("got %v", data)
			}
		})

		t.Run("should REJECT certificates when provided WRONG CA bundle", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			wrongDir := t.TempDir()
			wrongCaCert, _ := generateSelfSignedCertificate(t, wrongDir, "wrong-ca")
			_, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: wrongCaCert},
				VerifySsl:    boolPtr(true),
			})
			if err == nil {
				t.Error("expected certificate validation error")
			}
		})

		t.Run("should REJECT certificates when CA bundle file is corrupted", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			corrupted := filepath.Join(t.TempDir(), "corrupted-ca.pem")
			os.WriteFile(corrupted, []byte("-----BEGIN CERTIFICATE-----\nnot valid\n-----END CERTIFICATE-----"), 0o644)
			_, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: corrupted},
				VerifySsl:    boolPtr(true),
			})
			if err == nil {
				t.Error("expected certificate validation error")
			}
		})

		t.Run("should REJECT certificates when CA bundle file does not exist", func(t *testing.T) {
			GetCertsCache().Clear()
			srv := startE2EHTTPSServer(t)
			missing := filepath.Join(t.TempDir(), "does-not-exist.pem")
			_, err := FetchwithRequestOptions(srv.url+"/secure", nil, &config_types.RequestOptions{
				CABundlePath: &config_types.StringOrStrings{Value: missing},
				VerifySsl:    boolPtr(true),
			})
			if err == nil {
				t.Error("expected certificate validation error")
			}
		})
	})

	t.Run("Error handling", func(t *testing.T) {
		t.Run("should handle network errors gracefully", func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listener.Addr().String()
			listener.Close()
			if _, err := FetchwithRequestOptions("http://"+addr+"/nonexistent", nil, nil); err == nil {
				t.Error("expected connection error")
			}
		})

		t.Run("should handle malformed URLs", func(t *testing.T) {
			if _, err := FetchwithRequestOptions("not-a-valid-url", nil, nil); err == nil {
				t.Error("expected invalid URL error")
			}
		})
	})
}
