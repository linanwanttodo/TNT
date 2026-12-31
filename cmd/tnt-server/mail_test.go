// 文件说明：通过假 SMTP 服务器验证注册验证邮件、找回密码邮件与管理后台测试邮件接口。
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMailRecord struct {
	from string
	to   string
	data string
}

type fakeSMTPServer struct {
	ln       net.Listener
	mu       sync.Mutex
	messages []fakeMailRecord
	wg       sync.WaitGroup
}

func startFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake smtp: %v", err)
	}
	s := &fakeSMTPServer{ln: ln}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func(c net.Conn) {
				defer s.wg.Done()
				s.handle(c)
			}(conn)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeSMTPServer) port() string {
	_, port, _ := net.SplitHostPort(s.ln.Addr().String())
	return port
}

func (s *fakeSMTPServer) snapshot() []fakeMailRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeMailRecord(nil), s.messages...)
}

func smtpEnvelopeAddr(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.IndexByte(v, ' '); i >= 0 {
		v = v[:i]
	}
	return strings.Trim(v, "<>")
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	_, _ = fmt.Fprintf(conn, "220 fake ESMTP\r\n")
	var current fakeMailRecord
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			_, _ = fmt.Fprintf(conn, "250 fake\r\n")
		case strings.HasPrefix(upper, "HELO"):
			_, _ = fmt.Fprintf(conn, "250 fake\r\n")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			current = fakeMailRecord{from: smtpEnvelopeAddr(line[len("MAIL FROM:"):])}
			_, _ = fmt.Fprintf(conn, "250 OK\r\n")
		case strings.HasPrefix(upper, "RCPT TO:"):
			current.to = smtpEnvelopeAddr(line[len("RCPT TO:"):])
			_, _ = fmt.Fprintf(conn, "250 OK\r\n")
		case upper == "DATA":
			_, _ = fmt.Fprintf(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
			var b strings.Builder
			for {
				dataLine, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" || dataLine == ".\n" {
					break
				}
				if strings.HasPrefix(dataLine, "..") {
					dataLine = dataLine[1:]
				}
				b.WriteString(dataLine)
			}
			current.data = b.String()
			s.mu.Lock()
			s.messages = append(s.messages, current)
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, "250 OK\r\n")
		case upper == "QUIT":
			_, _ = fmt.Fprintf(conn, "221 Bye\r\n")
			return
		default:
			_, _ = fmt.Fprintf(conn, "250 OK\r\n")
		}
	}
}

// useFakeSMTP 将邮件发送指向假 SMTP 服务器并返回该服务器实例。
func useFakeSMTP(t *testing.T) *fakeSMTPServer {
	t.Helper()
	srv := startFakeSMTPServer(t)
	t.Setenv("BAREZEN_SMTP_HOST", "127.0.0.1")
	t.Setenv("BAREZEN_SMTP_PORT", srv.port())
	t.Setenv("BAREZEN_SMTP_USER", "")
	t.Setenv("BAREZEN_SMTP_PASS", "")
	t.Setenv("BAREZEN_SMTP_FROM", "no-reply@barezen.test")
	return srv
}

func waitForMail(t *testing.T, srv *fakeSMTPServer, n int) []fakeMailRecord {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs := srv.snapshot()
		if len(msgs) >= n {
			return msgs
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake smtp received %d messages, want %d", len(msgs), n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestRegisterSendsVerificationEmail 验证注册接口会向新用户发送包含验证令牌的链接。
func TestRegisterSendsVerificationEmail(t *testing.T) {
	useHighLimit(t)
	dir := t.TempDir()
	setTestDataDir(t, dir)
	t.Setenv("BAREZEN_PUBLIC_URL", "https://link.example.com")
	srv := useFakeSMTP(t)
	email := "register-mail@example.com"
	defer dropTestUser(email)

	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	rec := testRequest(t, mux, http.MethodPost, "/api/auth/register",
		fmt.Sprintf(`{"email":%q,"password":"password123"}`, email), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d (%s)", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, verifyTokenFile))
	if err != nil {
		t.Fatalf("read verify.json: %v", err)
	}
	var list []accountToken
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		t.Fatalf("verify.json = %s (err %v)", raw, err)
	}
	msgs := waitForMail(t, srv, 1)
	m := msgs[0]
	if m.to != email || m.from != "no-reply@barezen.test" {
		t.Fatalf("envelope = from %q to %q", m.from, m.to)
	}
	wantLink := "https://link.example.com/app/?verify=" + list[0].Token
	if !strings.Contains(m.data, wantLink) {
		t.Fatalf("verify email missing link %q:\n%s", wantLink, m.data)
	}
}

// TestForgotSendsResetEmail 验证找回密码接口会向已注册用户发送重置链接。
func TestForgotSendsResetEmail(t *testing.T) {
	useHighLimit(t)
	dir := t.TempDir()
	setTestDataDir(t, dir)
	t.Setenv("BAREZEN_PUBLIC_URL", "https://link.example.com")
	srv := useFakeSMTP(t)
	email := "forgot-mail@example.com"
	seedTestUser(email, "password123")
	defer dropTestUser(email)

	mux := http.NewServeMux()
	registerAccountRoutes(mux)
	rec := testRequest(t, mux, http.MethodPost, "/api/auth/forgot", fmt.Sprintf(`{"email":%q}`, email), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("forgot status = %d (%s)", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, resetTokenFile))
	if err != nil {
		t.Fatalf("read resets.json: %v", err)
	}
	var list []accountToken
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		t.Fatalf("resets.json = %s (err %v)", raw, err)
	}
	msgs := waitForMail(t, srv, 1)
	wantLink := "https://link.example.com/app/?reset=" + list[0].Token
	if !strings.Contains(msgs[0].data, wantLink) {
		t.Fatalf("reset email missing link %q:\n%s", wantLink, msgs[0].data)
	}
	if msgs[0].to != email {
		t.Fatalf("reset email to = %q, want %q", msgs[0].to, email)
	}
}

// TestAdminMailTestEndpoint 验证管理后台测试邮件接口需要管理员鉴权并发送邮件。
func TestAdminMailTestEndpoint(t *testing.T) {
	t.Setenv("BAREZEN_ADMIN_TOKEN", "admin-test-secret")
	srv := useFakeSMTP(t)

	mux := http.NewServeMux()
	registerAdminRoutes(mux)
	body := `{"to":"admin-mail@example.com","subject":"SMTP 测试","body":"这是一封测试邮件"}`
	if rec := testRequest(t, mux, http.MethodPost, "/api/admin/mail/test", body, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", rec.Code)
	}
	if rec := testRequest(t, mux, http.MethodPost, "/api/admin/mail/test",
		`{"to":"not-an-email"}`, "admin-test-secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid email status = %d, want 400", rec.Code)
	}
	rec := testRequest(t, mux, http.MethodPost, "/api/admin/mail/test", body, "admin-test-secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("mail test status = %d (%s)", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["ok"] != true || resp["mode"] != "smtp" {
		t.Fatalf("unexpected response: %#v", resp)
	}
	msgs := waitForMail(t, srv, 1)
	if msgs[0].to != "admin-mail@example.com" || !strings.Contains(msgs[0].data, "这是一封测试邮件") {
		t.Fatalf("unexpected test mail: %+v", msgs[0])
	}
}
