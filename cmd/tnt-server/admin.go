// 文件说明：提供管理后台的登录、用户管理、遥测开关、时序统计与版本发布等接口。
package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

//go:embed admin.html
var adminHTML []byte

func adminToken() string {
	if t := strings.TrimSpace(os.Getenv("BAREZEN_ADMIN_TOKEN")); t != "" {
		return t
	}
	return "admin-test-token"
}

func adminAuthorized(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return false
	}
	got := strings.TrimPrefix(auth, prefix)
	want := adminToken()
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !adminAuthorized(r) {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func handleAdminPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin" {
		http.Redirect(w, r, "/admin", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(adminHTML)
}

func registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/admin/login", protectAuth(handleAdminLogin))
	mux.HandleFunc("/api/admin/users", requireAdmin(handleAdminUsers))
	mux.HandleFunc("/api/admin/users/disable", requireAdmin(handleAdminDisableUser))
	mux.HandleFunc("/api/admin/users/plan", requireAdmin(handleAdminSetPlan))
	mux.HandleFunc("/api/admin/users/", requireAdmin(handleAdminDeleteUser))
	mux.HandleFunc("/api/admin/telemetry/summary", requireAdmin(handleTelemetrySummary))
	mux.HandleFunc("/api/admin/telemetry/timeseries", requireAdmin(handleTelemetryTimeseries))
	mux.HandleFunc("/api/admin/telemetry/toggle", requireAdmin(handleTelemetryToggle))
	mux.HandleFunc("/api/admin/version", requireAdmin(handleAdminVersion))
	mux.HandleFunc("/api/admin/push/devices", requireAdmin(handleAdminPushDevices))
	mux.HandleFunc("/api/admin/push/test", requireAdmin(handleAdminPushTest))
	mux.HandleFunc("/api/admin/push/queue", requireAdmin(handleAdminPushQueue))
	mux.HandleFunc("/api/admin/push/dispatch", requireAdmin(handleAdminPushDispatch))
	mux.HandleFunc("/api/admin/metrics", requireAdmin(handleAdminMetrics))
	mux.HandleFunc("/api/admin/mail/test", requireAdmin(handleAdminMailTest))
	mux.HandleFunc("/api/version", handlePublicVersion)
	mux.HandleFunc("/api/telemetry/status", handleTelemetryStatus)

	mux.HandleFunc("/admin", handleAdminPage)
	mux.HandleFunc("/admin/", handleAdminPage)
}

func handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	provided := strings.TrimSpace(body.Token)
	if provided == "" {
		provided = body.Password
	}
	if subtle.ConstantTimeCompare([]byte(provided), []byte(adminToken())) != 1 {
		writeErr(w, http.StatusUnauthorized, "invalid admin token")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "token": adminToken()})
}

func handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	list := adminUsersSnapshot(r.URL.Query().Get("q"))
	out := make([]map[string]any, 0, len(list))
	for _, u := range list {
		out = append(out, publicUser(u))
	}
	writeJSON(w, map[string]any{"users": out, "total": len(out)})
}

func handleAdminDisableUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Email    string `json:"email"`
		Disabled *bool  `json:"disabled"`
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
	usersMu.Lock()
	defer usersMu.Unlock()
	u, ok := users[email]
	if !ok {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if body.Disabled != nil {
		u.Disabled = *body.Disabled
	} else {
		u.Disabled = !u.Disabled
	}
	if err := saveUsersLocked(); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist users")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "user": publicUser(u)})
}

func handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	raw := strings.TrimPrefix(r.URL.Path, "/api/admin/users/")
	unescaped, err := url.PathUnescape(raw)
	if err != nil {
		unescaped = raw
	}
	email := strings.ToLower(strings.TrimSpace(unescaped))
	if email == "" {
		writeErr(w, http.StatusBadRequest, "email required")
		return
	}
	usersMu.Lock()
	defer usersMu.Unlock()
	if _, ok := users[email]; !ok {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	delete(users, email)
	for tok, addr := range tokens {
		if addr == email {
			delete(tokens, tok)
		}
	}
	if err := saveUsersLocked(); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to persist users")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "email": email})
}

type telemetryEntry struct {
	AgentID   string  `json:"agentId"`
	ModelID   string  `json:"modelId"`
	Requests  float64 `json:"requests"`
	TokensIn  float64 `json:"tokensIn"`
	TokensOut float64 `json:"tokensOut"`
	OS        string  `json:"os"`
	Day       string  `json:"day"`
}

type telemetryLine struct {
	InstallationID string           `json:"installationId"`
	ClientVersion  string           `json:"clientVersion"`
	OS             string           `json:"os"`
	Day            string           `json:"day"`
	Entries        []telemetryEntry `json:"entries"`
	AgentID        string           `json:"agentId"`
	ModelID        string           `json:"modelId"`
	Requests       float64          `json:"requests"`
	TokensIn       float64          `json:"tokensIn"`
	TokensOut      float64          `json:"tokensOut"`
}

type telemetryAgg struct {
	count     int64
	requests  int64
	tokensIn  int64
	tokensOut int64
}

func (a *telemetryAgg) add(e telemetryEntry) {
	a.count++
	a.requests += int64(e.Requests)
	a.tokensIn += int64(e.TokensIn)
	a.tokensOut += int64(e.TokensOut)
}

func sortedDimRows(agg map[string]*telemetryAgg, field string) []map[string]any {
	keys := make([]string, 0, len(agg))
	for k := range agg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		a := agg[k]
		rows = append(rows, map[string]any{
			field:       k,
			"count":     a.count,
			"requests":  a.requests,
			"tokensIn":  a.tokensIn,
			"tokensOut": a.tokensOut,
		})
	}
	return rows
}

func normKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "unknown"
	}
	return s
}

type telemetryDataset struct {
	byAgent       map[string]*telemetryAgg
	byModel       map[string]*telemetryAgg
	byOS          map[string]*telemetryAgg
	byDay         map[string]*telemetryAgg
	installations int
	batches       int64
}

// collectTelemetryDataset 从 SQLite 遥测表读取批次并按 agent / model / OS / 日期聚合，
// 同时统计批次与安装数，供概览和图表接口共用。
func collectTelemetryDataset() telemetryDataset {
	ds := telemetryDataset{
		byAgent: map[string]*telemetryAgg{},
		byModel: map[string]*telemetryAgg{},
		byOS:    map[string]*telemetryAgg{},
		byDay:   map[string]*telemetryAgg{},
	}
	installations := map[string]bool{}
	inc := func(m map[string]*telemetryAgg, key string, e telemetryEntry) {
		a := m[key]
		if a == nil {
			a = &telemetryAgg{}
			m[key] = a
		}
		a.add(e)
	}
	// 获取当前数据目录对应的存储，首次打开会导入旧 telemetry.jsonl。
	db := appDB()
	if db == nil {
		return ds
	}
	payloads, err := db.ListTelemetryPayloads()
	if err != nil {
		return ds
	}
	for _, line := range payloads {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 解析单条遥测批次并累计各维度统计。
		var tl telemetryLine
		if err := json.Unmarshal([]byte(line), &tl); err != nil {
			continue
		}
		ds.batches++
		if tl.InstallationID != "" {
			installations[tl.InstallationID] = true
		}
		items := tl.Entries
		if len(items) == 0 && (tl.AgentID != "" || tl.ModelID != "") {
			items = []telemetryEntry{{
				AgentID: tl.AgentID, ModelID: tl.ModelID,
				Requests: tl.Requests, TokensIn: tl.TokensIn, TokensOut: tl.TokensOut,
			}}
		}
		for _, e := range items {
			// 逐项统计代理、模型、系统与日期维度。
			osKey := e.OS
			if osKey == "" {
				osKey = tl.OS
			}
			dayKey := e.Day
			if dayKey == "" {
				dayKey = tl.Day
			}
			inc(ds.byAgent, normKey(e.AgentID), e)
			inc(ds.byModel, normKey(e.ModelID), e)
			inc(ds.byOS, normKey(osKey), e)
			inc(ds.byDay, normKey(dayKey), e)
		}
	}
	ds.installations = len(installations)
	return ds
}

func handleTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ds := collectTelemetryDataset()

	total := &telemetryAgg{}
	for _, a := range ds.byAgent {
		total.count += a.count
		total.requests += a.requests
		total.tokensIn += a.tokensIn
		total.tokensOut += a.tokensOut
	}

	writeJSON(w, map[string]any{
		"enabled": telemetryAccepted(),
		"totals": map[string]any{
			"batches":       ds.batches,
			"entries":       total.count,
			"requests":      total.requests,
			"tokensIn":      total.tokensIn,
			"tokensOut":     total.tokensOut,
			"installations": ds.installations,
		},
		"byAgent": sortedDimRows(ds.byAgent, "agentId"),
		"byModel": sortedDimRows(ds.byModel, "modelId"),
		"byOS":    sortedDimRows(ds.byOS, "os"),
		"byDay":   sortedDimRows(ds.byDay, "day"),
	})
}

// topDimRows 按总 tokens 倒序截取前 limit 项，并补充 tokens 汇总字段。
func topDimRows(agg map[string]*telemetryAgg, field string, limit int) []map[string]any {
	rows := sortedDimRows(agg, field)
	tokens := make(map[string]int64, len(rows))
	for _, row := range rows {
		total := row["tokensIn"].(int64) + row["tokensOut"].(int64)
		tokens[row[field].(string)] = total
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti := tokens[rows[i][field].(string)]
		tj := tokens[rows[j][field].(string)]
		if ti != tj {
			return ti > tj
		}
		ri, _ := rows[i]["requests"].(int64)
		rj, _ := rows[j]["requests"].(int64)
		return ri > rj
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	for _, row := range rows {
		row["tokens"] = tokens[row[field].(string)]
	}
	return rows
}

// handleTelemetryTimeseries 返回图表所需的时间序列、Top 维度与当前会话数。
func handleTelemetryTimeseries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ds := collectTelemetryDataset()
	days := make([]string, 0, len(ds.byDay))
	for day := range ds.byDay {
		days = append(days, day)
	}
	sort.Strings(days)
	series := make([]map[string]any, 0, len(days))
	for _, day := range days {
		a := ds.byDay[day]
		series = append(series, map[string]any{
			"day":       day,
			"entries":   a.count,
			"requests":  a.requests,
			"tokensIn":  a.tokensIn,
			"tokensOut": a.tokensOut,
			"tokens":    a.tokensIn + a.tokensOut,
		})
	}
	activeSessions, totalSessions := 0, 0
	if h := activeHub(); h != nil {
		activeSessions, totalSessions = h.SessionStats()
	}
	writeJSON(w, map[string]any{
		"series":        series,
		"topAgents":     topDimRows(ds.byAgent, "agentId", 8),
		"topModels":     topDimRows(ds.byModel, "modelId", 8),
		"osSplit":       topDimRows(ds.byOS, "os", 8),
		"sessions":      map[string]any{"active": activeSessions, "total": totalSessions},
		"installations": ds.installations,
	})
}

func handleTelemetryToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
		Off     *bool `json:"off"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	path := dataPath("telemetry-off")
	_, statErr := os.Stat(path)
	enabled := statErr != nil
	if body.Enabled != nil {
		enabled = *body.Enabled
	} else if body.Off != nil {
		enabled = !*body.Off
	} else {
		enabled = !enabled
	}
	if enabled {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			writeErr(w, http.StatusInternalServerError, "failed to toggle telemetry")
			return
		}
	} else {
		if err := ensureDataDir(); err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to create data dir")
			return
		}
		if err := os.WriteFile(path, []byte("off\n"), 0o600); err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to toggle telemetry")
			return
		}
	}
	writeJSON(w, map[string]any{"ok": true, "enabled": enabled})
}

func handleTelemetryStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, map[string]any{"enabled": telemetryAccepted(), "accepted": telemetryAccepted()})
}

func handlePublicVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, loadVersion())
}

func handleAdminVersion(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, loadVersion())
	case http.MethodPost:
		var v versionInfo
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid body")
			return
		}
		v.Version = strings.TrimSpace(v.Version)
		if v.Version == "" {
			writeErr(w, http.StatusBadRequest, "version required")
			return
		}
		v.UpdatedAt = time.Now().Unix()
		if err := saveVersion(v); err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to save version")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "version": v})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleAdminPushDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	devices := listPushDevices()
	writeJSON(w, map[string]any{"devices": devices, "total": len(devices)})
}

func handleAdminPushTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		DeviceID string `json:"deviceId"`
		Platform string `json:"platform"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		Message  string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	if body.Title == "" {
		body.Title = "TNT test"
	}
	msg := strings.TrimSpace(body.Body)
	if msg == "" {
		msg = strings.TrimSpace(body.Message)
	}
	if msg == "" {
		msg = "Test notification from admin console"
	}
	rec := pushRecord{
		ID:        "push-" + randID(8),
		DeviceID:  strings.TrimSpace(body.DeviceID),
		Platform:  strings.TrimSpace(body.Platform),
		Title:     body.Title,
		Body:      msg,
		Status:    "queued",
		CreatedAt: time.Now().Unix(),
	}
	if rec.DeviceID == "" {
		rec.DeviceID = "all"
	}
	if rec.Platform == "" {
		rec.Platform = "all"
	}
	if err := ensureDataDir(); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create data dir")
		return
	}
	pushLogMu.Lock()
	f, err := os.OpenFile(dataPath("push.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		b, _ := json.Marshal(rec)
		_, _ = f.Write(append(b, '\n'))
		_ = f.Close()
	}
	pushLogMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to write push log")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "record": rec})
}
