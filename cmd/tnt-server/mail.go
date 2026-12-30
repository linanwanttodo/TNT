// 文件说明：拼接账号邮件中的链接并处理管理后台的测试邮件接口。
package main

import (
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/server/mail"
)

// publicBaseURL 返回用于拼接邮件链接的外部访问地址，优先使用 BAREZEN_PUBLIC_URL。
func publicBaseURL(r *http.Request) string {
	if v := strings.TrimSpace(os.Getenv("BAREZEN_PUBLIC_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	scheme := "http"
	host := ""
	if r != nil {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
		} else if r.TLS != nil {
			scheme = "https"
		}
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		host = "127.0.0.1:8787"
	}
	return scheme + "://" + host
}

// sendVerificationEmail 向新注册用户发送邮箱验证链接。
func sendVerificationEmail(r *http.Request, to, token string) {
	link := publicBaseURL(r) + "/app/?verify=" + url.QueryEscape(token)
	subject := "验证你的 TNT 邮箱"
	text := fmt.Sprintf("你好，\n\n请点击以下链接验证你的邮箱（24 小时内有效）：\n%s\n\n如果这不是你本人的操作，请忽略此邮件。\n", link)
	htmlBody := fmt.Sprintf("<p>你好，</p><p>请点击以下链接验证你的邮箱（24 小时内有效）：</p><p><a href=\"%s\">%s</a></p><p>如果这不是你本人的操作，请忽略此邮件。</p>",
		html.EscapeString(link), html.EscapeString(link))
	if err := mail.Send(mail.Message{To: to, Subject: subject, Text: text, HTML: htmlBody}); err != nil {
		log.Printf("send verify email to %s: %v", to, err)
	}
}

// sendResetEmail 向申请找回密码的用户发送密码重置链接。
func sendResetEmail(r *http.Request, to, token string) {
	link := publicBaseURL(r) + "/app/?reset=" + url.QueryEscape(token)
	subject := "重置你的 TNT 密码"
	text := fmt.Sprintf("你好，\n\n请点击以下链接重置密码（30 分钟内有效）：\n%s\n\n如果这不是你本人的操作，请忽略此邮件。\n", link)
	htmlBody := fmt.Sprintf("<p>你好，</p><p>请点击以下链接重置密码（30 分钟内有效）：</p><p><a href=\"%s\">%s</a></p><p>如果这不是你本人的操作，请忽略此邮件。</p>",
		html.EscapeString(link), html.EscapeString(link))
	if err := mail.Send(mail.Message{To: to, Subject: subject, Text: text, HTML: htmlBody}); err != nil {
		log.Printf("send reset email to %s: %v", to, err)
	}
}

// handleAdminMailTest 供管理后台发送一封测试邮件，用于验证 SMTP 配置是否可用。
func handleAdminMailTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		To      string `json:"to"`
		Email   string `json:"email"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
		Message string `json:"message"`
	}
	if !readJSONBody(w, r, &body, maxJSONBodyBytes, true) {
		return
	}
	to := strings.TrimSpace(body.To)
	if to == "" {
		to = strings.TrimSpace(body.Email)
	}
	to = strings.ToLower(to)
	if !validEmail(to) {
		writeErr(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	subject := strings.TrimSpace(body.Subject)
	if subject == "" {
		subject = "TNT 测试邮件"
	}
	text := strings.TrimSpace(body.Body)
	if text == "" {
		text = strings.TrimSpace(body.Message)
	}
	if text == "" {
		text = "这是一封来自 TNT 管理后台的测试邮件，说明 SMTP 配置可以正常投递。"
	}
	if err := mail.Send(mail.Message{To: to, Subject: subject, Text: text}); err != nil {
		writeErr(w, http.StatusBadGateway, "邮件发送失败: "+err.Error())
		return
	}
	mode := "log"
	if mail.Enabled() {
		mode = "smtp"
	}
	writeJSON(w, map[string]any{"ok": true, "to": to, "mode": mode})
}
