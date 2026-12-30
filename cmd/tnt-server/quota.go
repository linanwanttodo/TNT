// 文件说明：实现按套餐划分的每日 token 配额、配额查询接口以及管理端套餐修改接口。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// 各套餐的每日 token 配额上限。
const (
	freeDailyTokenLimit = 100_000
	proDailyTokenLimit  = 1_000_000
	teamDailyTokenLimit = 5_000_000
)

// planDailyLimits 定义标准套餐名称到每日 token 上限的映射。
var planDailyLimits = map[string]int{
	"Free": freeDailyTokenLimit,
	"Pro":  proDailyTokenLimit,
	"Team": teamDailyTokenLimit,
}

// quotaResp 是 /api/quota 返回的配额状态结构。
type quotaResp struct {
	Plan      string `json:"plan"`
	Limit     int    `json:"limit"`
	Used      int    `json:"used"`
	Remaining int    `json:"remaining"`
	Date      string `json:"date"`
	ResetAt   int64  `json:"resetAt"`
	Exceeded  bool   `json:"exceeded"`
}

// normalizePlan 将套餐名称规范化为 Free/Pro/Team，无法识别时回退到 Free。
func normalizePlan(plan string) string {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "pro":
		return "Pro"
	case "team":
		return "Team"
	default:
		return "Free"
	}
}

// validPlan 判断套餐名称是否属于受支持的套餐之一。
func validPlan(plan string) bool {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "free", "pro", "team":
		return true
	}
	return false
}

// planDailyLimit 返回指定套餐的每日 token 上限。
func planDailyLimit(plan string) int {
	if limit, ok := planDailyLimits[normalizePlan(plan)]; ok {
		return limit
	}
	return freeDailyTokenLimit
}

// todayLabel 返回当前本地日期字符串，与遥测记录中的 day 字段格式一致。
func todayLabel(now time.Time) string {
	return now.Format("2006-01-02")
}

// buildQuota 根据用户套餐与当日 token 用量构造配额状态。
func buildQuota(plan string, used int, now time.Time) quotaResp {
	plan = normalizePlan(plan)
	limit := planDailyLimit(plan)
	if used < 0 {
		used = 0
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	return quotaResp{
		Plan:      plan,
		Limit:     limit,
		Used:      used,
		Remaining: remaining,
		Date:      todayLabel(now),
		ResetAt:   next.Unix(),
		Exceeded:  used >= limit,
	}
}

// userTodayTokens 统计用户绑定安装标识在指定日期的 token 用量。
func userTodayTokens(installIDs []string, day string) int {
	usage := buildUsageFromTelemetry(installIDs)
	for _, d := range usage.Days {
		if d.Label == day {
			return d.Tokens
		}
	}
	return 0
}

// quotaForEmail 按邮箱查询用户并返回配额状态，用户不存在时返回 false。
func quotaForEmail(email string) (quotaResp, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	usersMu.Lock()
	u := users[email]
	if u == nil {
		usersMu.Unlock()
		return quotaResp{}, false
	}
	ids := append([]string(nil), u.InstallationIDs...)
	plan := u.Plan
	usersMu.Unlock()
	now := time.Now()
	used := userTodayTokens(ids, todayLabel(now))
	return buildQuota(plan, used, now), true
}

// quotaErrorForEmail 校验用户是否仍有可用配额，超额时返回明确的 JSON-RPC 错误。
func quotaErrorForEmail(email string) *protocol.Error {
	q, ok := quotaForEmail(email)
	if !ok || !q.Exceeded {
		return nil
	}
	return &protocol.Error{
		Code:    protocol.ErrQuotaExceeded,
		Message: fmt.Sprintf("daily token quota exceeded: used %d of %d tokens for %s plan", q.Used, q.Limit, q.Plan),
		Data: map[string]any{
			"plan":      q.Plan,
			"limit":     q.Limit,
			"used":      q.Used,
			"remaining": q.Remaining,
			"date":      q.Date,
			"resetAt":   q.ResetAt,
		},
	}
}

// handleAccountQuota 返回当前登录用户的套餐配额与当日用量。
func handleAccountQuota(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if u.Disabled {
		writeErr(w, http.StatusForbidden, "该账号已被禁用")
		return
	}
	usersMu.Lock()
	ids := append([]string(nil), u.InstallationIDs...)
	plan := u.Plan
	usersMu.Unlock()
	now := time.Now()
	used := userTodayTokens(ids, todayLabel(now))
	writeJSON(w, buildQuota(plan, used, now))
}

// handleAdminSetPlan 允许管理员修改指定用户的套餐。
func handleAdminSetPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Email string `json:"email"`
		Plan  string `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" {
		writeErr(w, http.StatusBadRequest, "email required")
		return
	}
	if !validPlan(body.Plan) {
		writeErr(w, http.StatusBadRequest, "invalid plan: must be free, pro or team")
		return
	}
	plan := normalizePlan(body.Plan)
	usersMu.Lock()
	u, ok := users[email]
	if !ok {
		usersMu.Unlock()
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	u.Plan = plan
	if err := saveUsersLocked(); err != nil {
		usersMu.Unlock()
		writeErr(w, http.StatusInternalServerError, "failed to persist users")
		return
	}
	ids := append([]string(nil), u.InstallationIDs...)
	pub := publicUser(u)
	usersMu.Unlock()
	now := time.Now()
	quota := buildQuota(plan, userTodayTokens(ids, todayLabel(now)), now)
	writeJSON(w, map[string]any{"ok": true, "user": pub, "quota": quota})
}
