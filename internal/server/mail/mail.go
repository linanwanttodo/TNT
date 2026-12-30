// 文件说明：提供基于 SMTP 的邮件发送功能；未配置 SMTP 时将邮件内容输出到标准输出。
package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

const (
	envHost = "BAREZEN_SMTP_HOST"
	envPort = "BAREZEN_SMTP_PORT"
	envUser = "BAREZEN_SMTP_USER"
	envPass = "BAREZEN_SMTP_PASS"
	envFrom = "BAREZEN_SMTP_FROM"
)

// Config 保存 SMTP 连接参数以及日志模式下的输出目标。
type Config struct {
	Host string
	Port string
	User string
	Pass string
	From string
	// Out 仅在未配置 SMTP 时使用，为空则输出到标准输出。
	Out io.Writer
}

// Message 表示一封待发送的邮件。
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

// FromEnv 从环境变量读取 SMTP 配置。
func FromEnv() Config {
	return Config{
		Host: strings.TrimSpace(os.Getenv(envHost)),
		Port: strings.TrimSpace(os.Getenv(envPort)),
		User: strings.TrimSpace(os.Getenv(envUser)),
		Pass: os.Getenv(envPass),
		From: strings.TrimSpace(os.Getenv(envFrom)),
	}
}

// Enabled 报告当前配置是否启用了真实 SMTP 发送。
func Enabled() bool {
	return FromEnv().Enabled()
}

// Enabled 报告该配置是否配置了 SMTP 服务器地址。
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.Host) != ""
}

// Send 使用环境变量配置发送邮件。
func Send(msg Message) error {
	return FromEnv().Send(msg)
}

// Send 按配置发送邮件；若未配置 SMTP，则将邮件内容打印到标准输出。
func (c Config) Send(msg Message) error {
	to, err := parseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("收件人地址无效: %w", err)
	}
	msg.To = to
	if strings.TrimSpace(msg.Subject) == "" {
		msg.Subject = "(无主题)"
	}

	from := strings.TrimSpace(c.From)
	if from == "" {
		if c.Enabled() {
			from = c.User
		}
		if from == "" {
			from = "no-reply@barezen.local"
		}
	}
	fromAddr, err := parseAddress(from)
	if err != nil {
		return fmt.Errorf("发件人地址无效: %w", err)
	}

	raw := buildMessage(fromAddr, to, msg)
	if !c.Enabled() {
		out := c.Out
		if out == nil {
			out = os.Stdout
		}
		_, err := fmt.Fprintf(out, "[mail] SMTP 未配置，邮件仅输出到日志\nFrom: %s\nTo: %s\nSubject: %s\n\n%s\n",
			fromAddr, to, msg.Subject, strings.TrimRight(msg.Text, "\n"))
		return err
	}
	return c.sendSMTP(fromAddr, to, raw)
}

// parseAddress 解析单个邮箱地址并返回规范化后的地址部分。
func parseAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("地址为空")
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", errors.New("地址包含非法换行")
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil {
		return "", err
	}
	return addr.Address, nil
}

// buildMessage 组装符合 RFC 5322 的原始邮件内容。
func buildMessage(from, to string, msg Message) []byte {
	var b bytes.Buffer
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(msg.Subject)
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + randomID() + "@barezen.local>\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")

	if strings.TrimSpace(msg.HTML) == "" {
		b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
		b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
		b.WriteString(msg.Text)
		return b.Bytes()
	}

	boundary := "barezen-" + randomID()
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(msg.Text)
	b.WriteString("\r\n--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(msg.HTML)
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.Bytes()
}

// sendSMTP 通过真实 SMTP 服务器投递邮件。
func (c Config) sendSMTP(from, to string, raw []byte) error {
	host := strings.TrimSpace(c.Host)
	port := strings.TrimSpace(c.Port)
	if port == "" {
		port = "587"
	}
	addr := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	tlsConfig := &tls.Config{ServerName: host}

	var (
		conn        net.Conn
		err         error
		implicitTLS bool
	)
	// 465 端口通常直接使用隐式 TLS，其余端口由 net/smtp 按需升级 STARTTLS。
	if port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
		implicitTLS = true
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("连接 SMTP 服务器失败: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()

	if !implicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("STARTTLS 失败: %w", err)
			}
		}
	}
	if c.User != "" {
		auth := smtp.PlainAuth("", c.User, c.Pass, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// randomID 生成用于 Message-ID 与 MIME 分隔符的随机十六进制字符串。
func randomID() string {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}
