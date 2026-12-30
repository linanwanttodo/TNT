// 文件说明：处理设备推送令牌注册、Hub 事件到推送队列的转换，以及推送队列与管理指标查询。
package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/hub"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// 服务端启动时间与当前 Hub 的全局引用，供管理指标和推送钩子使用。
var (
	serverStartTime = time.Now()
	hubRefMu        sync.RWMutex
	hubRef          *hub.Hub
)

// setActiveHub 设置全局活跃 Hub 引用。
func setActiveHub(h *hub.Hub) {
	hubRefMu.Lock()
	hubRef = h
	hubRefMu.Unlock()
}

// activeHub 读取全局活跃 Hub 引用。
func activeHub() *hub.Hub {
	hubRefMu.RLock()
	defer hubRefMu.RUnlock()
	return hubRef
}

// handleDeviceRegister 处理设备注册：校验令牌并保存设备信息用于后续推送。
func handleDeviceRegister(w http.ResponseWriter, r *http.Request) {
	// 仅允许 POST 请求。
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// 解析请求体并合并兼容字段：token 为空时回退到 pushToken，lastSeen 为空时使用 lastActiveAt。
	var body struct {
		DeviceID     string `json:"deviceId"`
		DisplayName  string `json:"displayName"`
		Platform     string `json:"platform"`
		Token        string `json:"token"`
		PushToken    string `json:"pushToken"`
		LastSeen     int64  `json:"lastSeen"`
		LastActiveAt int64  `json:"lastActiveAt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		token = strings.TrimSpace(body.PushToken)
	}
	if token == "" {
		writeErr(w, http.StatusBadRequest, "token required")
		return
	}
	lastSeen := body.LastSeen
	if lastSeen == 0 {
		lastSeen = body.LastActiveAt
	}
	// 去除字段空白后注册设备，并返回保存后的记录。
	device := registerPushDevice(pushDevice{
		DeviceID:    strings.TrimSpace(body.DeviceID),
		DisplayName: strings.TrimSpace(body.DisplayName),
		Platform:    strings.TrimSpace(body.Platform),
		Token:       token,
		LastSeen:    lastSeen,
	})
	writeJSON(w, map[string]any{"ok": true, "device": device})
}

// handleHubPushEvent 是 Hub 的事件回调钩子，将需要用户关注的事件
// 转换为排队中的推送记录，但此处不执行任何外部投递。
func handleHubPushEvent(ev protocol.Event) {
	// 仅处理回合完成、请求输入与工具授权三类事件，其余事件忽略。
	// 按事件类型构造文案，并在正文中附带会话标识后缀。
	switch ev.Method {
	case "chat/turnComplete", "chat/inputRequested", "chat/toolCallAuthRequired":
	default:
		return
	}
	chatID, _ := ev.Params["chat"].(string)
	title, body := pushForHubEvent(ev)
	if _, err := enqueuePush(pushRecord{
		ID:        "push-" + randID(8),
		DeviceID:  "all",
		Platform:  "all",
		Title:     title,
		Body:      body,
		Event:     ev.Method,
		ChatID:    chatID,
		Status:    "queued",
		CreatedAt: time.Now().Unix(),
	}); err != nil {
		log.Println("push queue enqueue:", err)
	}
}

// pushForHubEvent 根据事件类型生成推送标题与正文。
func pushForHubEvent(ev protocol.Event) (title, body string) {
	chat, _ := ev.Params["chat"].(string)
	suffix := ""
	if chat != "" {
		suffix = " (session " + chat + ")"
	}
	switch ev.Method {
	case "chat/turnComplete":
		title = "Task complete"
		body = "The agent finished a turn" + suffix + "."
	case "chat/inputRequested":
		title = "Input requested"
		body = "The agent is waiting for your input" + suffix + "."
	case "chat/toolCallAuthRequired":
		title = "Approval required"
		toolName := ""
		if auth, ok := ev.Params["auth"].(map[string]any); ok {
			toolName, _ = auth["toolName"].(string)
		}
		if toolName == "" {
			toolName, _ = ev.Params["toolName"].(string)
		}
		if toolName != "" {
			body = fmt.Sprintf("Tool %q requires authorization%s.", toolName, suffix)
		} else {
			body = "A tool call requires authorization" + suffix + "."
		}
	}
	return title, body
}

// handleAdminPushQueue 返回当前待发送的推送队列及总数。
func handleAdminPushQueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	queue := listPendingPushes()
	writeJSON(w, map[string]any{"queue": queue, "total": len(queue)})
}

// handleAdminPushDispatch 将队列中的记录投递到已注册设备：
// 配置了 BAREZEN_FCM_CREDENTIALS 时通过 FCM HTTP v1 发送，仅在提供方接受消息后标记为已派发；
// 未配置凭据时记录日志并保持原有的直接标记为已派发行为。
func handleAdminPushDispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ID  string   `json:"id"`
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	// 合并单个 ID 与批量 IDs 后执行派发。
	ids := body.IDs
	if id := strings.TrimSpace(body.ID); id != "" {
		ids = append(ids, id)
	}
	results, remaining, err := dispatchPushesDetailed(ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to dispatch push queue")
		return
	}
	dispatched, failed := 0, 0
	for _, res := range results {
		if res.Status == "dispatched" {
			dispatched++
		} else if res.Failed > 0 {
			failed++
		}
	}
	writeJSON(w, map[string]any{
		"ok": true, "dispatched": dispatched, "remaining": remaining, "failed": failed, "results": results,
	})
}

// pushDispatchResult 描述单条推送记录本次投递的结果。
type pushDispatchResult struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Devices int    `json:"devices"`
	Sent    int    `json:"sent"`
	Failed  int    `json:"failed"`
	Error   string `json:"error,omitempty"`
}

// fcmCredentials 对应 Google 服务账号 JSON 中发送 FCM 所需的字段。
type fcmCredentials struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
	TokenURI     string `json:"token_uri"`
}

// fcmTokenCache 缓存 OAuth 访问令牌，避免每次派发都重新换取令牌。
type fcmTokenCache struct {
	mu        sync.Mutex
	key       string
	token     string
	expiresAt time.Time
}

var (
	fcmHTTPClient = &http.Client{Timeout: 15 * time.Second}
	fcmTokens     fcmTokenCache
)

// dispatchPushes 将匹配的排队推送投递并返回派发成功数量与剩余排队数量。
func dispatchPushes(ids []string) (dispatched, remaining int, err error) {
	results, remaining, err := dispatchPushesDetailed(ids)
	if err != nil {
		return 0, remaining, err
	}
	for _, res := range results {
		if res.Status == "dispatched" {
			dispatched++
		}
	}
	return dispatched, remaining, nil
}

// dispatchPushesDetailed 执行推送派发并返回逐条结果。
// 网络投递期间不持有队列锁，投递完成后再统一回写状态与结果。
func dispatchPushesDetailed(ids []string) (results []pushDispatchResult, remaining int, err error) {
	want := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	// 读取需要派发的排队记录快照。
	pushQueueMu.Lock()
	all := readPushQueueLocked()
	targets := make([]pushRecord, 0, len(all))
	for _, rec := range all {
		if rec.Status != "queued" {
			continue
		}
		if len(want) > 0 && !want[rec.ID] {
			continue
		}
		targets = append(targets, rec)
	}
	pushQueueMu.Unlock()

	results = make([]pushDispatchResult, 0, len(targets))
	if len(targets) > 0 {
		creds, credErr := loadFCMCredentials()
		if credErr != nil {
			err = credErr
			for _, rec := range targets {
				results = append(results, pushDispatchResult{ID: rec.ID, Status: "queued", Error: credErr.Error()})
			}
		} else if creds == nil {
			// 未配置凭据时保持旧行为：记录日志并直接标记为已派发。
			log.Printf("push dispatch: 未配置 BAREZEN_FCM_CREDENTIALS，跳过真实发送并将 %d 条推送标记为已派发", len(targets))
			for _, rec := range targets {
				results = append(results, pushDispatchResult{ID: rec.ID, Status: "dispatched"})
			}
		} else {
			results, err = sendQueuedPushes(creds, targets)
		}
	}

	// 回写每条记录的状态与投递结果。
	now := time.Now().Unix()
	resultByID := make(map[string]pushDispatchResult, len(results))
	for _, res := range results {
		resultByID[res.ID] = res
	}
	pushQueueMu.Lock()
	final := readPushQueueLocked()
	changed := false
	for i := range final {
		res, ok := resultByID[final[i].ID]
		if !ok || final[i].Status != "queued" {
			continue
		}
		final[i].Devices = res.Devices
		final[i].Sent = res.Sent
		final[i].Failed = res.Failed
		final[i].LastError = truncateText(res.Error, 512)
		if res.Status == "dispatched" {
			final[i].Status = "dispatched"
			final[i].DispatchedAt = now
		}
		changed = true
	}
	for _, rec := range final {
		if rec.Status == "queued" {
			remaining++
		}
	}
	var writeErr error
	if changed {
		writeErr = writePushQueueLocked(final)
	}
	pushQueueMu.Unlock()
	if err == nil && writeErr != nil {
		err = writeErr
	}
	if err != nil {
		log.Println("push dispatch:", err)
	}
	return results, remaining, err
}

// loadFCMCredentials 从环境变量读取服务账号 JSON；未配置时返回 nil。
func loadFCMCredentials() (*fcmCredentials, error) {
	raw := strings.TrimSpace(os.Getenv("BAREZEN_FCM_CREDENTIALS"))
	if raw == "" {
		return nil, nil
	}
	var creds fcmCredentials
	if err := json.Unmarshal([]byte(raw), &creds); err != nil {
		return nil, fmt.Errorf("BAREZEN_FCM_CREDENTIALS 不是有效的服务账号 JSON: %w", err)
	}
	creds.ProjectID = strings.TrimSpace(creds.ProjectID)
	creds.ClientEmail = strings.TrimSpace(creds.ClientEmail)
	creds.PrivateKeyID = strings.TrimSpace(creds.PrivateKeyID)
	creds.TokenURI = strings.TrimSpace(creds.TokenURI)
	if creds.ClientEmail == "" {
		return nil, fmt.Errorf("FCM 服务账号缺少 client_email")
	}
	if creds.PrivateKey == "" {
		return nil, fmt.Errorf("FCM 服务账号缺少 private_key")
	}
	if creds.ProjectID == "" {
		return nil, fmt.Errorf("FCM 服务账号缺少 project_id")
	}
	if creds.TokenURI == "" {
		creds.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &creds, nil
}

// fcmAPIBase 返回 FCM HTTP v1 的接口根地址，测试时可通过 BAREZEN_FCM_API 指向假服务。
func fcmAPIBase() string {
	base := strings.TrimSpace(os.Getenv("BAREZEN_FCM_API"))
	if base == "" {
		base = "https://fcm.googleapis.com"
	}
	return strings.TrimRight(base, "/")
}

// fcmSignedJWT 使用服务账号私钥生成 RS256 签名的 OAuth 断言。
func fcmSignedJWT(creds *fcmCredentials, tokenURI string, now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(creds.PrivateKey))
	if block == nil {
		return "", fmt.Errorf("FCM private_key 不是有效的 PEM 数据")
	}
	var key *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("FCM private_key 不是 RSA 私钥")
		}
		key = rsaKey
	} else if rsaKey, pkcs1Err := x509.ParsePKCS1PrivateKey(block.Bytes); pkcs1Err == nil {
		key = rsaKey
	} else {
		return "", fmt.Errorf("解析 FCM private_key 失败: %w", err)
	}
	enc := base64.RawURLEncoding
	headerJSON, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(map[string]any{
		"iss":   creds.ClientEmail,
		"scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud":   tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	signingInput := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("签名 FCM JWT 失败: %w", err)
	}
	return signingInput + "." + enc.EncodeToString(sig), nil
}

// fcmAccessToken 获取并缓存 OAuth 访问令牌。
func fcmAccessToken(creds *fcmCredentials, tokenURI string, now time.Time) (string, error) {
	key := creds.ClientEmail + "|" + creds.PrivateKeyID + "|" + tokenURI
	fcmTokens.mu.Lock()
	if fcmTokens.token != "" && fcmTokens.key == key && now.Add(30*time.Second).Before(fcmTokens.expiresAt) {
		token := fcmTokens.token
		fcmTokens.mu.Unlock()
		return token, nil
	}
	fcmTokens.mu.Unlock()

	assertion, err := fcmSignedJWT(creds, tokenURI, now)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	req, err := http.NewRequest(http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := fcmHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 FCM 访问令牌失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("FCM 令牌接口返回 %d: %s", resp.StatusCode, truncateText(string(body), 512))
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("解析 FCM 令牌响应失败: %w", err)
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("FCM 令牌响应缺少 access_token")
	}
	ttl := time.Duration(payload.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = time.Hour
	}
	refreshMargin := time.Minute
	if ttl <= 2*refreshMargin {
		refreshMargin = ttl / 2
	}
	fcmTokens.mu.Lock()
	fcmTokens.key = key
	fcmTokens.token = payload.AccessToken
	fcmTokens.expiresAt = now.Add(ttl - refreshMargin)
	fcmTokens.mu.Unlock()
	return payload.AccessToken, nil
}

// matchingPushDevices 根据推送记录的设备与平台筛选已注册且带令牌的设备。
func matchingPushDevices(rec pushRecord, devices []pushDevice) []pushDevice {
	platform := strings.ToLower(strings.TrimSpace(rec.Platform))
	deviceID := strings.TrimSpace(rec.DeviceID)
	out := make([]pushDevice, 0, len(devices))
	for _, dev := range devices {
		if strings.TrimSpace(dev.Token) == "" {
			continue
		}
		if platform != "" && platform != "all" && !strings.EqualFold(strings.TrimSpace(dev.Platform), platform) {
			continue
		}
		if deviceID != "" && deviceID != "all" && dev.DeviceID != deviceID {
			continue
		}
		out = append(out, dev)
	}
	return out
}

// sendQueuedPushes 通过 FCM HTTP v1 向每条推送匹配的设备令牌发送消息。
func sendQueuedPushes(creds *fcmCredentials, targets []pushRecord) ([]pushDispatchResult, error) {
	devices := listPushDevices()
	base := fcmAPIBase()
	tokenURI := creds.TokenURI
	// 指向假 FCM 服务时，令牌接口也走该假服务，便于测试完整流程。
	if strings.TrimSpace(os.Getenv("BAREZEN_FCM_API")) != "" {
		tokenURI = base + "/token"
	}
	results := make([]pushDispatchResult, 0, len(targets))
	accessToken, err := fcmAccessToken(creds, tokenURI, time.Now())
	if err != nil {
		// 获取令牌失败时保留排队状态并记录错误，稍后可重试。
		for _, rec := range targets {
			results = append(results, pushDispatchResult{
				ID: rec.ID, Status: "queued", Devices: len(matchingPushDevices(rec, devices)), Error: err.Error(),
			})
		}
		return results, err
	}
	sendURL := base + "/v1/projects/" + url.PathEscape(creds.ProjectID) + "/messages:send"
	for _, rec := range targets {
		devs := matchingPushDevices(rec, devices)
		res := pushDispatchResult{ID: rec.ID, Devices: len(devs)}
		if len(devs) == 0 {
			log.Printf("push dispatch: 推送 %s 没有匹配的已注册设备令牌，直接标记为已派发", rec.ID)
			res.Status = "dispatched"
			results = append(results, res)
			continue
		}
		for _, dev := range devs {
			if sendErr := sendFCMHTTPv1(sendURL, accessToken, dev.Token, rec); sendErr != nil {
				res.Failed++
				if res.Error == "" {
					res.Error = sendErr.Error()
				} else {
					res.Error = res.Error + "; " + sendErr.Error()
				}
				res.Error = truncateText(res.Error, 512)
				log.Printf("push dispatch: 推送 %s 发送到设备 %s 失败: %v", rec.ID, dev.DeviceID, sendErr)
				continue
			}
			res.Sent++
		}
		if res.Failed > 0 {
			res.Status = "queued"
		} else {
			res.Status = "dispatched"
		}
		results = append(results, res)
	}
	return results, nil
}

// sendFCMHTTPv1 调用 FCM HTTP v1 接口发送一条通知消息。
func sendFCMHTTPv1(sendURL, accessToken, deviceToken string, rec pushRecord) error {
	payload := map[string]any{
		"message": map[string]any{
			"token":        deviceToken,
			"notification": map[string]string{"title": rec.Title, "body": rec.Body},
			"data": map[string]string{
				"pushId": rec.ID,
				"event":  rec.Event,
				"chatId": rec.ChatID,
			},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, sendURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := fcmHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求 FCM 发送接口失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &errResp) == nil && errResp.Error.Message != "" {
		return fmt.Errorf("FCM 返回 %d: %s", resp.StatusCode, truncateText(errResp.Error.Message, 512))
	}
	return fmt.Errorf("FCM 返回 %d: %s", resp.StatusCode, truncateText(string(body), 512))
}

// truncateText 去除首尾空白并截断过长文本，避免错误信息无限增长。
func truncateText(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// telemetryBatchCount 返回 SQLite 中记录的遥测批次数量。
func telemetryBatchCount() int64 {
	db := appDB()
	if db == nil {
		return 0
	}
	n, err := db.CountTelemetry()
	if err != nil {
		return 0
	}
	return n
}

// handleAdminMetrics 返回管理后台指标：用户数、会话数、遥测批次、推送计数与运行时长。
func handleAdminMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	usersMu.Lock()
	totalUsers := len(users)
	usersMu.Unlock()

	// 汇总活跃 Hub 的会话统计与推送队列计数。
	activeSessions, totalSessions := 0, 0
	if h := activeHub(); h != nil {
		activeSessions, totalSessions = h.SessionStats()
	}
	pushesQueued, pushesDispatched := pushQueueCounts()
	uptime := int64(time.Since(serverStartTime).Seconds())
	if uptime < 0 {
		uptime = 0
	}
	writeJSON(w, map[string]any{
		"totalUsers":       totalUsers,
		"activeSessions":   activeSessions,
		"totalSessions":    totalSessions,
		"telemetryBatches": telemetryBatchCount(),
		"pushesQueued":     pushesQueued,
		"pushesDispatched": pushesDispatched,
		"pushesPending":    pushesQueued - pushesDispatched,
		"uptime":           uptime,
		"uptimeSeconds":    uptime,
	})
}
