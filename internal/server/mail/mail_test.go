// 文件说明：测试邮件模块的日志兜底模式与基于假 SMTP 服务器的真实投递流程。
package mail

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
)

type fakeSMTPMail struct {
	from string
	to   string
	data string
}

type fakeSMTPServer struct {
	ln       net.Listener
	mu       sync.Mutex
	messages []fakeSMTPMail
	user     string
	pass     string
	wg       sync.WaitGroup
}

func startFakeSMTP(t *testing.T, user, pass string) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake smtp: %v", err)
	}
	s := &fakeSMTPServer{ln: ln, user: user, pass: pass}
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

func extractSMTPAddr(v string) string {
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
	var current fakeSMTPMail
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			_, _ = fmt.Fprintf(conn, "250-fake\r\n250-AUTH PLAIN\r\n250 OK\r\n")
		case strings.HasPrefix(upper, "HELO"):
			_, _ = fmt.Fprintf(conn, "250 fake\r\n")
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			arg := strings.TrimSpace(line[len("AUTH PLAIN"):])
			if arg == "" {
				_, _ = fmt.Fprintf(conn, "334 \r\n")
				next, err := r.ReadString('\n')
				if err != nil {
					return
				}
				arg = strings.TrimSpace(next)
			}
			raw, _ := base64.StdEncoding.DecodeString(arg)
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 && parts[1] == s.user && parts[2] == s.pass {
				_, _ = fmt.Fprintf(conn, "235 2.7.0 Authentication successful\r\n")
			} else {
				_, _ = fmt.Fprintf(conn, "535 5.7.8 Authentication failed\r\n")
			}
		case strings.HasPrefix(upper, "MAIL FROM:"):
			current = fakeSMTPMail{from: extractSMTPAddr(line[len("MAIL FROM:"):])}
			_, _ = fmt.Fprintf(conn, "250 OK\r\n")
		case strings.HasPrefix(upper, "RCPT TO:"):
			current.to = extractSMTPAddr(line[len("RCPT TO:"):])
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

func (s *fakeSMTPServer) snapshot() []fakeSMTPMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeSMTPMail(nil), s.messages...)
}

// TestLogModeWhenSMTPUnset 验证未配置 SMTP 时邮件只输出到标准输出目标且不报错。
func TestLogModeWhenSMTPUnset(t *testing.T) {
	t.Setenv(envHost, "")
	t.Setenv(envPort, "")
	t.Setenv(envUser, "")
	t.Setenv(envPass, "")
	t.Setenv(envFrom, "")
	if Enabled() {
		t.Fatalf("Enabled() = true when BAREZEN_SMTP_HOST is unset")
	}
	var buf bytes.Buffer
	err := (Config{Out: &buf}).Send(Message{
		To:      "user@example.com",
		Subject: "重置密码",
		Text:    "点击链接：http://example.com/reset?token=abc",
	})
	if err != nil {
		t.Fatalf("log mode send: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"To: user@example.com", "Subject: 重置密码", "reset?token=abc"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log output missing %q:\n%s", want, out)
		}
	}
}

// TestSMTPDelivery 验证通过假 SMTP 服务器完成认证、投递并包含完整邮件内容。
func TestSMTPDelivery(t *testing.T) {
	srv := startFakeSMTP(t, "smtp-user", "smtp-pass")
	cfg := Config{
		Host: "127.0.0.1",
		Port: srv.port(),
		User: "smtp-user",
		Pass: "smtp-pass",
		From: "no-reply@example.com",
	}
	err := cfg.Send(Message{
		To:      "user@example.com",
		Subject: "邮箱验证",
		Text:    "请打开 http://example.com/verify?token=xyz",
		HTML:    "<a href=\"http://example.com/verify?token=xyz\">验证</a>",
	})
	if err != nil {
		t.Fatalf("smtp send: %v", err)
	}
	msgs := srv.snapshot()
	if len(msgs) != 1 {
		t.Fatalf("fake smtp received %d messages, want 1", len(msgs))
	}
	m := msgs[0]
	if m.from != "no-reply@example.com" || m.to != "user@example.com" {
		t.Fatalf("envelope = from %q to %q", m.from, m.to)
	}
	for _, want := range []string{
		"From: no-reply@example.com",
		"To: user@example.com",
		"multipart/alternative",
		"http://example.com/verify?token=xyz",
		"Subject: =?utf-8?",
	} {
		if !strings.Contains(m.data, want) {
			t.Fatalf("message missing %q:\n%s", want, m.data)
		}
	}
}

// TestSMTPAuthFailure 验证 SMTP 认证失败时返回明确错误。
func TestSMTPAuthFailure(t *testing.T) {
	srv := startFakeSMTP(t, "right-user", "right-pass")
	cfg := Config{
		Host: "127.0.0.1",
		Port: srv.port(),
		User: "wrong-user",
		Pass: "wrong-pass",
		From: "no-reply@example.com",
	}
	err := cfg.Send(Message{To: "user@example.com", Subject: "test", Text: "body"})
	if err == nil || !strings.Contains(err.Error(), "认证") {
		t.Fatalf("send error = %v, want authentication failure", err)
	}
}

// TestInvalidRecipient 验证空收件人或非法地址会被拒绝。
func TestInvalidRecipient(t *testing.T) {
	if err := (Config{Out: &bytes.Buffer{}}).Send(Message{Subject: "x", Text: "y"}); err == nil {
		t.Fatalf("empty recipient was accepted")
	}
	if err := (Config{Out: &bytes.Buffer{}}).Send(Message{To: "not-an-email", Subject: "x", Text: "y"}); err == nil {
		t.Fatalf("invalid recipient was accepted")
	}
}
