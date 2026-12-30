// 文件说明：集中定义请求体大小与密码长度限制，并提供 JSON 请求体解析、邮箱与密码校验工具。
package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"
)

const (
	// 普通 JSON 接口的请求体上限为 1MB。
	maxJSONBodyBytes = 1 << 20
	// 遥测批量上报的请求体上限为 8MB。
	maxTelemetryBodyBytes = 8 << 20
	// 密码最短长度。
	minPasswordLen = 8
)

// readJSONBody 统一解析 JSON 请求体：限制大小、按需拒绝未知字段并拒绝尾随数据。
func readJSONBody(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64, strict bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			writeErr(w, http.StatusRequestEntityTooLarge, "请求体过大")
		case strings.Contains(err.Error(), "unknown field"):
			writeErr(w, http.StatusBadRequest, "包含未知字段")
		default:
			writeErr(w, http.StatusBadRequest, "invalid body")
		}
		return false
	}
	// 请求体只能包含一个 JSON 对象。
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return false
	}
	return true
}

// validEmail 校验邮箱格式，要求是纯地址且域名包含点号。
func validEmail(email string) bool {
	if email == "" || len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return false
	}
	domain := email[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") ||
		strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	return true
}

// validPassword 检查密码长度是否满足最低要求。
func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= minPasswordLen
}
