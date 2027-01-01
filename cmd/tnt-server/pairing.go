// 文件说明：实现设备配对服务，包括配对码生命周期、设备认领与撤销、连接请求以及中继会话管理。
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/e2ee"
	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

const (
	pairingCodeTTL      = 5 * time.Minute
	pairingCodeLen      = 6
	pairingCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	pairingExpiredGrace = time.Hour
	relaySessionTTL     = time.Hour
	pairingStoreFile    = "pairing.json"
)

var (
	errPairingNotFound    = errors.New("pairing code not found")
	errPairingExpired     = errors.New("pairing code expired")
	errPairingClaimed     = errors.New("pairing code already paired")
	errDeviceNotFound     = errors.New("device not found")
	errDeviceRevoked      = errors.New("device revoked")
	errDeviceExists       = errors.New("device id already exists")
	errConnectReqNotFound = errors.New("connect request not found")
	errConnectReqClosed   = errors.New("connect request already handled")
	errInvalidPublicKey   = errors.New("invalid public key")
)

type pairedDevice struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Platform    string `json:"platform"`
	PublicKey   string `json:"publicKey,omitempty"`
	PairedAt    int64  `json:"pairedAt"`
	LastSeen    int64  `json:"lastSeen"`
	Revoked     bool   `json:"revoked"`
	// PushToken 保存设备登记的推送令牌（FCM），通过 /link-pair/v0/devices/{id}/push-token 写入。
	PushToken string `json:"pushToken,omitempty"`
}

type pairingCode struct {
	Code      string    `json:"code"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	DeviceID  string    `json:"deviceId,omitempty"`
}

type relaySessionGrant struct {
	SID       string `json:"sid"`
	RelayURL  string `json:"relayUrl"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	Protocol  string `json:"protocol"`
}

type connectRequest struct {
	ID            string             `json:"requestId"`
	DeviceID      string             `json:"deviceId"`
	MachineID     string             `json:"machineId"`
	IDEInstanceID string             `json:"ideInstanceId"`
	SessionID     string             `json:"sessionId,omitempty"`
	Protocol      string             `json:"protocol"`
	Status        string             `json:"status"`
	CreatedAt     int64              `json:"createdAt"`
	AcceptedAt    int64              `json:"acceptedAt,omitempty"`
	RelaySession  *relaySessionGrant `json:"relaySession,omitempty"`
}

type claimInput struct {
	Code            string `json:"code"`
	DeviceID        string `json:"deviceId"`
	DisplayName     string `json:"displayName"`
	Platform        string `json:"platform"`
	PublicKey       string `json:"publicKey"`
	InstallationKey string `json:"installationKey"`
	Model           string `json:"model"`
	ScanOnly        bool   `json:"scanOnly"`
}

type connectRequestInput struct {
	DeviceID      string `json:"deviceId"`
	MachineID     string `json:"machineId"`
	IDEInstanceID string `json:"ideInstanceId"`
	SessionID     string `json:"sessionId"`
	Protocol      string `json:"protocol"`
}

type pairingStore struct {
	Devices []*pairedDevice `json:"devices"`
}

type pairingService struct {
	mu       sync.Mutex
	now      func() time.Time
	hostKey  e2ee.KeyPair
	codes    map[string]*pairingCode
	devices  []*pairedDevice
	requests []*connectRequest
}

func newPairingService(now func() time.Time) *pairingService {
	if now == nil {
		now = time.Now
	}
	hostKey, err := e2ee.GenerateKeyPair()
	if err != nil {
		panic("pairing: host key generation failed: " + err.Error())
	}
	s := &pairingService{now: now, hostKey: hostKey, codes: map[string]*pairingCode{}}
	if err := s.loadDevicesLocked(); err != nil {
		log.Println("pairing: load devices:", err)
	}
	// 从 SQLite 恢复尚未过期的配对码。
	s.loadCodesLocked()
	return s
}

// loadDevicesLocked 从 SQLite 加载配对设备，首次打开会自动导入旧 pairing.json。
func (s *pairingService) loadDevicesLocked() error {
	db := appDB()
	if db == nil {
		return nil
	}
	list, err := db.ListPairedDevices()
	if err != nil {
		return err
	}
	for _, rec := range list {
		// 跳过空 ID 记录并还原为配对设备结构。
		if strings.TrimSpace(rec.ID) == "" {
			continue
		}
		s.devices = append(s.devices, &pairedDevice{
			ID: rec.ID, DisplayName: rec.DisplayName, Platform: rec.Platform, PublicKey: rec.PublicKey,
			PairedAt: rec.PairedAt, LastSeen: rec.LastSeen, Revoked: rec.Revoked,
		})
	}
	return nil
}

// loadCodesLocked 从 SQLite 恢复配对码到内存缓存。
func (s *pairingService) loadCodesLocked() {
	db := appDB()
	if db == nil {
		return
	}
	list, err := db.ListPairingCodes()
	if err != nil {
		return
	}
	for _, rec := range list {
		// 将毫秒时间戳还原为 time.Time 并放入内存映射。
		s.codes[rec.Code] = &pairingCode{
			Code: rec.Code, Status: rec.Status, CreatedAt: time.UnixMilli(rec.CreatedAt),
			ExpiresAt: time.UnixMilli(rec.ExpiresAt), DeviceID: rec.DeviceID,
		}
	}
}

// persistCodeLocked 将单条配对码写入 SQLite。
func (s *pairingService) persistCodeLocked(pc *pairingCode) {
	if pc == nil {
		return
	}
	db := appDB()
	if db == nil {
		return
	}
	_ = db.SavePairingCode(tntstore.PairingCode{
		Code: pc.Code, Status: pc.Status, CreatedAt: pc.CreatedAt.UnixMilli(),
		ExpiresAt: pc.ExpiresAt.UnixMilli(), DeviceID: pc.DeviceID,
	})
}

// saveDevicesLocked 将配对设备写入 SQLite，并同步写出兼容用的 pairing.json。
func (s *pairingService) saveDevicesLocked() error {
	db := appDB()
	if db != nil {
		// 转换为存储层配对设备列表。
		stored := make([]tntstore.PairedDevice, 0, len(s.devices))
		for _, d := range s.devices {
			stored = append(stored, tntstore.PairedDevice{
				ID: d.ID, DisplayName: d.DisplayName, Platform: d.Platform, PublicKey: d.PublicKey,
				PairedAt: d.PairedAt, LastSeen: d.LastSeen, Revoked: d.Revoked,
			})
		}
		if err := db.SavePairedDevices(stored); err != nil {
			return err
		}
	}
	// 写出旧版 JSON 快照供兼容读取。
	st := pairingStore{Devices: s.devices}
	if st.Devices == nil {
		st.Devices = []*pairedDevice{}
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath(pairingStoreFile), append(b, '\n'))
}

// normalizeDevicePublicKey 校验可选的 base64 X25519 公钥并返回其规范化编码。
func normalizeDevicePublicKey(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	key, err := e2ee.ParsePublicKey(raw)
	if err != nil {
		return "", errInvalidPublicKey
	}
	return key.String(), nil
}

func normalizePairingCode(raw string) string {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, " ", "")
	raw = strings.ReplaceAll(raw, "-", "")
	return raw
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("pairing: crypto/rand unavailable: " + err.Error())
	}
	return b
}

func randomHex(n int) string {
	return hex.EncodeToString(randomBytes((n + 1) / 2))[:n]
}

func randomPairingCode() string {
	b := randomBytes(pairingCodeLen)
	code := make([]byte, pairingCodeLen)
	for i := range code {
		code[i] = pairingCodeAlphabet[int(b[i])%len(pairingCodeAlphabet)]
	}
	return string(code)
}

// purgeCodesLocked 清理超过宽限期仍未使用的配对码。
func (s *pairingService) purgeCodesLocked(now time.Time) {
	for code, pc := range s.codes {
		if now.Sub(pc.ExpiresAt) > pairingExpiredGrace {
			// 删除内存缓存和数据库中的配对码。
			if db := appDB(); db != nil {
				_ = db.DeletePairingCode(code)
			}
			delete(s.codes, code)
		}
	}
}

func (s *pairingService) createCode() pairingCode {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.purgeCodesLocked(now)
	code := randomPairingCode()
	for s.codes[code] != nil {
		code = randomPairingCode()
	}
	pc := &pairingCode{
		Code:      code,
		Status:    "pending",
		CreatedAt: now,
		ExpiresAt: now.Add(pairingCodeTTL),
	}
	s.codes[code] = pc
	// 将新建配对码持久化到 SQLite。
	s.persistCodeLocked(pc)
	return *pc
}

func (s *pairingService) lookupCodeLocked(raw string) (*pairingCode, error) {
	code := normalizePairingCode(raw)
	if code == "" {
		return nil, errPairingNotFound
	}
	pc, ok := s.codes[code]
	if !ok {
		return nil, errPairingNotFound
	}
	if pc.Status != "paired" && !s.now().Before(pc.ExpiresAt) {
		// 标记过期时同步更新数据库状态。
		pc.Status = "expired"
		s.persistCodeLocked(pc)
	}
	return pc, nil
}

func (s *pairingService) status(raw string) (pairingCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pc, err := s.lookupCodeLocked(raw)
	if err != nil {
		return pairingCode{}, err
	}
	return *pc, nil
}

func (s *pairingService) findDeviceLocked(id string) *pairedDevice {
	for _, d := range s.devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (s *pairingService) claim(in claimInput) (pairingCode, *pairedDevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pc, err := s.lookupCodeLocked(in.Code)
	if err != nil {
		return pairingCode{}, nil, err
	}
	switch pc.Status {
	case "expired":
		return *pc, nil, errPairingExpired
	case "paired":
		return *pc, nil, errPairingClaimed
	}
	wantsDevice := !in.ScanOnly && (strings.TrimSpace(in.DisplayName) != "" ||
		strings.TrimSpace(in.Platform) != "" ||
		strings.TrimSpace(in.PublicKey) != "" ||
		strings.TrimSpace(in.DeviceID) != "" ||
		strings.TrimSpace(in.InstallationKey) != "")
	if !wantsDevice {
		pc.Status = "scanned"
		// 仅扫码不登记设备时也持久化状态。
		s.persistCodeLocked(pc)
		return *pc, nil, nil
	}
	publicKey, err := normalizeDevicePublicKey(in.PublicKey)
	if err != nil {
		return *pc, nil, err
	}
	id := strings.TrimSpace(in.DeviceID)
	if id != "" {
		if s.findDeviceLocked(id) != nil {
			return *pc, nil, errDeviceExists
		}
	} else {
		for {
			id = "dev-" + randomHex(10)
			if s.findDeviceLocked(id) == nil {
				break
			}
		}
	}
	now := s.now().Unix()
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		name = strings.TrimSpace(in.Model)
	}
	if name == "" {
		name = "Device"
	}
	platform := strings.TrimSpace(in.Platform)
	if platform == "" {
		platform = "unknown"
	}
	d := &pairedDevice{
		ID:          id,
		DisplayName: name,
		Platform:    platform,
		PublicKey:   publicKey,
		PairedAt:    now,
		LastSeen:    now,
	}
	s.devices = append(s.devices, d)
	if err := s.saveDevicesLocked(); err != nil {
		s.devices = s.devices[:len(s.devices)-1]
		return *pc, nil, err
	}
	pc.Status = "paired"
	pc.DeviceID = d.ID
	// 配对成功后持久化配对码状态。
	s.persistCodeLocked(pc)
	registerPushDevice(pushDevice{DeviceID: d.ID, DisplayName: d.DisplayName, Platform: d.Platform})
	cp := *d
	return *pc, &cp, nil
}

func (s *pairingService) listDevices(includeRevoked bool) []pairedDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]pairedDevice, 0, len(s.devices))
	for _, d := range s.devices {
		if d.Revoked && !includeRevoked {
			continue
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PairedAt != out[j].PairedAt {
			return out[i].PairedAt > out[j].PairedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *pairingService) revokeDevice(id string) (*pairedDevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.findDeviceLocked(id)
	if d == nil {
		return nil, errDeviceNotFound
	}
	if !d.Revoked {
		d.Revoked = true
		if err := s.saveDevicesLocked(); err != nil {
			d.Revoked = false
			return nil, err
		}
	}
	for _, req := range s.requests {
		if req.DeviceID == id && req.Status == "pending" {
			req.Status = "revoked"
		}
	}
	cp := *d
	return &cp, nil
}

func (s *pairingService) createConnectRequest(in connectRequestInput) (*connectRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deviceID := strings.TrimSpace(in.DeviceID)
	if deviceID == "" {
		return nil, errDeviceNotFound
	}
	d := s.findDeviceLocked(deviceID)
	if d == nil {
		return nil, errDeviceNotFound
	}
	if d.Revoked {
		return nil, errDeviceRevoked
	}
	now := s.now()
	machineID := strings.TrimSpace(in.MachineID)
	if machineID == "" {
		machineID = "machine-local"
	}
	ideID := strings.TrimSpace(in.IDEInstanceID)
	if ideID == "" {
		ideID = "ide-1"
	}
	protocol := strings.TrimSpace(in.Protocol)
	if protocol == "" {
		protocol = "ahp"
	}
	req := &connectRequest{
		ID:            "req-" + randomHex(10),
		DeviceID:      deviceID,
		MachineID:     machineID,
		IDEInstanceID: ideID,
		SessionID:     strings.TrimSpace(in.SessionID),
		Protocol:      protocol,
		Status:        "pending",
		CreatedAt:     now.Unix(),
	}
	if d.LastSeen != now.Unix() {
		d.LastSeen = now.Unix()
		_ = s.saveDevicesLocked()
	}
	s.requests = append(s.requests, req)
	return copyConnectRequest(req), nil
}

func (s *pairingService) listConnectRequests(deviceID, status string) []connectRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	deviceID = strings.TrimSpace(deviceID)
	status = strings.ToLower(strings.TrimSpace(status))
	out := make([]connectRequest, 0, len(s.requests))
	for _, req := range s.requests {
		if deviceID != "" && req.DeviceID != deviceID {
			continue
		}
		if status != "" && req.Status != status {
			continue
		}
		out = append(out, *copyConnectRequest(req))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *pairingService) acceptConnectRequest(id, relayURL, sessionID string) (*connectRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var req *connectRequest
	for _, candidate := range s.requests {
		if candidate.ID == id {
			req = candidate
			break
		}
	}
	if req == nil {
		return nil, errConnectReqNotFound
	}
	d := s.findDeviceLocked(req.DeviceID)
	if d == nil {
		return nil, errDeviceNotFound
	}
	if d.Revoked {
		return nil, errDeviceRevoked
	}
	if req.Status == "accepted" {
		return copyConnectRequest(req), nil
	}
	if req.Status != "pending" {
		return nil, errConnectReqClosed
	}
	if sid := strings.TrimSpace(sessionID); sid != "" {
		req.SessionID = sid
	}
	now := s.now()
	req.Status = "accepted"
	req.AcceptedAt = now.Unix()
	req.RelaySession = &relaySessionGrant{
		SID:       "sid-" + randomHex(10),
		RelayURL:  relayURL,
		Token:     randomHex(32),
		ExpiresAt: now.Add(relaySessionTTL).UnixMilli(),
		Protocol:  req.Protocol,
	}
	registerRelaySession(req.RelaySession, req.SessionID)
	return copyConnectRequest(req), nil
}

func copyConnectRequest(req *connectRequest) *connectRequest {
	cp := *req
	if req.RelaySession != nil {
		grant := *req.RelaySession
		cp.RelaySession = &grant
	}
	return &cp
}

func relayURLFor(r *http.Request) string {
	scheme := "ws"
	if r.TLS != nil {
		scheme = "wss"
	}
	host := r.Host
	if host == "" {
		host = "127.0.0.1:8787"
	}
	return scheme + "://" + host + "/ws"
}

func deviceJSON(d pairedDevice) map[string]any {
	out := map[string]any{
		"id":          d.ID,
		"deviceId":    d.ID,
		"displayName": d.DisplayName,
		"platform":    d.Platform,
		"pairedAt":    d.PairedAt,
		"lastSeen":    d.LastSeen,
		"revoked":     d.Revoked,
	}
	if d.PublicKey != "" {
		out["publicKey"] = d.PublicKey
	}
	return out
}

func connectRequestJSON(req connectRequest) map[string]any {
	out := map[string]any{
		"requestId":     req.ID,
		"id":            req.ID,
		"deviceId":      req.DeviceID,
		"machineId":     req.MachineID,
		"ideInstanceId": req.IDEInstanceID,
		"protocol":      req.Protocol,
		"status":        req.Status,
		"createdAt":     req.CreatedAt,
	}
	if req.SessionID != "" {
		out["sessionId"] = req.SessionID
	}
	if req.AcceptedAt != 0 {
		out["acceptedAt"] = req.AcceptedAt
	}
	if req.RelaySession != nil {
		out["relaySession"] = req.RelaySession
	}
	return out
}

func (s *pairingService) statusResponse(pc pairingCode) map[string]any {
	now := s.now()
	remaining := 0
	if pc.Status != "paired" && pc.Status != "expired" {
		if d := pc.ExpiresAt.Sub(now); d > 0 {
			remaining = int((d + time.Second - 1) / time.Second)
		}
	}
	expiresAt := pc.ExpiresAt.UTC().Format(time.RFC3339)
	hostPublicKey := s.hostKey.Public.String()
	pairing := map[string]any{
		"code":          pc.Code,
		"status":        pc.Status,
		"expiresAt":     expiresAt,
		"hostPublicKey": hostPublicKey,
	}
	if pc.DeviceID != "" {
		pairing["deviceId"] = pc.DeviceID
	}
	resp := map[string]any{
		"code":             pc.Code,
		"status":           pc.Status,
		"expiresAt":        expiresAt,
		"expiresInSeconds": remaining,
		"hostPublicKey":    hostPublicKey,
		"e2ee": map[string]any{
			"protocol":      e2ee.ProtocolName,
			"hostPublicKey": hostPublicKey,
		},
		"pairing": pairing,
	}
	if pc.DeviceID != "" {
		resp["deviceId"] = pc.DeviceID
	}
	return resp
}

func (s *pairingService) handlePairing(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var body struct {
			HostID   string `json:"hostId"`
			DeviceID string `json:"deviceId"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)).Decode(&body)
		pc := s.createCode()
		flat := normalizePairingCode(pc.Code)
		host := r.Host
		if host == "" {
			host = "127.0.0.1:8787"
		}
		writeJSON(w, map[string]any{
			"code":             pc.Code,
			"expiresAt":        pc.ExpiresAt.UTC().Format(time.RFC3339),
			"expiresInSeconds": int(pairingCodeTTL.Seconds()),
			"relayUrl":         relayURLFor(r),
			"qrPayload":        "tnt://pair?code=" + url.QueryEscape(flat) + "&host=" + url.QueryEscape(host),
		})
	case http.MethodGet:
		code := r.URL.Query().Get("code")
		if strings.TrimSpace(code) == "" {
			writeErr(w, http.StatusBadRequest, "code required")
			return
		}
		pc, err := s.status(code)
		if err != nil {
			writeErr(w, http.StatusNotFound, "pairing code not found")
			return
		}
		writeJSON(w, s.statusResponse(pc))
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *pairingService) handlePairingClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in claimInput
	if !readJSONBody(w, r, &in, maxJSONBodyBytes, false) {
		return
	}
	pc, dev, err := s.claim(in)
	switch {
	case err == nil:
	case errors.Is(err, errPairingNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, errPairingExpired):
		resp := s.statusResponse(pc)
		resp["error"] = err.Error()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGone)
		_ = json.NewEncoder(w).Encode(resp)
		return
	case errors.Is(err, errInvalidPublicKey):
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, errPairingClaimed), errors.Is(err, errDeviceExists):
		writeErr(w, http.StatusConflict, err.Error())
		return
	default:
		log.Println("pairing: claim:", err)
		writeErr(w, http.StatusInternalServerError, "failed to pair device")
		return
	}
	resp := s.statusResponse(pc)
	resp["ok"] = true
	if dev != nil {
		resp["device"] = deviceJSON(*dev)
	}
	writeJSON(w, resp)
}

func (s *pairingService) handleDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	includeRevoked := strings.EqualFold(r.URL.Query().Get("includeRevoked"), "true") ||
		r.URL.Query().Get("includeRevoked") == "1"
	list := s.listDevices(includeRevoked)
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		out = append(out, deviceJSON(d))
	}
	writeJSON(w, map[string]any{"devices": out, "total": len(out)})
}

func (s *pairingService) handleDeviceByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/link-pair/v0/devices/"), "/")
	// 形如 {id}/push-token 的路径用于登记或移除设备的推送令牌。
	if strings.HasSuffix(rest, "/push-token") {
		s.handlePushToken(w, r, strings.TrimSuffix(rest, "/push-token"))
		return
	}
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, err := url.PathUnescape(rest)
	if err != nil || id == "" || strings.Contains(id, "/") {
		writeErr(w, http.StatusBadRequest, "device id required")
		return
	}
	dev, err := s.revokeDevice(id)
	switch {
	case err == nil:
	case errors.Is(err, errDeviceNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
		return
	default:
		log.Println("pairing: revoke device:", err)
		writeErr(w, http.StatusInternalServerError, "failed to revoke device")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "device": deviceJSON(*dev)})
}

// handlePushToken 处理 PUT / DELETE /link-pair/v0/devices/{id}/push-token。
func (s *pairingService) handlePushToken(w http.ResponseWriter, r *http.Request, rawID string) {
	id, err := url.PathUnescape(rawID)
	if err != nil || id == "" || strings.Contains(id, "/") {
		writeErr(w, http.StatusBadRequest, "device id required")
		return
	}
	switch r.Method {
	case http.MethodPut, http.MethodPost:
		var in struct {
			Token string `json:"token"`
		}
		if !readJSONBody(w, r, &in, maxJSONBodyBytes, false) {
			return
		}
		if strings.TrimSpace(in.Token) == "" {
			writeErr(w, http.StatusBadRequest, "token required")
			return
		}
		dev, err := s.setPushToken(id, strings.TrimSpace(in.Token))
		switch {
		case err == nil:
		case errors.Is(err, errDeviceNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
			return
		default:
			writeErr(w, http.StatusInternalServerError, "failed to save push token")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "device": deviceJSON(*dev)})
	case http.MethodDelete:
		dev, err := s.setPushToken(id, "")
		switch {
		case err == nil:
		case errors.Is(err, errDeviceNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
			return
		default:
			writeErr(w, http.StatusInternalServerError, "failed to clear push token")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "device": deviceJSON(*dev)})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// setPushToken 更新指定设备的推送令牌并持久化，空字符串表示清除。
func (s *pairingService) setPushToken(id, token string) (*pairedDevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev := s.findDeviceLocked(id)
	if dev == nil {
		return nil, errDeviceNotFound
	}
	dev.PushToken = token
	dev.LastSeen = time.Now().UnixMilli()
	if err := s.saveDevicesLocked(); err != nil {
		return nil, err
	}
	copied := *dev
	return &copied, nil
}

func (s *pairingService) handleConnectRequests(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		deviceID := r.URL.Query().Get("deviceId")
		status := r.URL.Query().Get("status")
		list := s.listConnectRequests(deviceID, status)
		out := make([]map[string]any, 0, len(list))
		for _, req := range list {
			out = append(out, connectRequestJSON(req))
		}
		writeJSON(w, map[string]any{"requests": out, "total": len(out)})
	case http.MethodPost:
		var in connectRequestInput
		if !readJSONBody(w, r, &in, maxJSONBodyBytes, false) {
			return
		}
		req, err := s.createConnectRequest(in)
		switch {
		case err == nil:
		case errors.Is(err, errDeviceNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
			return
		case errors.Is(err, errDeviceRevoked):
			writeErr(w, http.StatusForbidden, err.Error())
			return
		default:
			log.Println("pairing: create connect request:", err)
			writeErr(w, http.StatusInternalServerError, "failed to create connect request")
			return
		}
		hostEventsPublish("connectionRequestUpdate", map[string]any{"requestId": req.ID, "status": "pending"})
		writeJSON(w, connectRequestJSON(*req))
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *pairingService) handleConnectRequestByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/link-pair/v0/connect-requests/"), "/")
	if !strings.HasSuffix(rest, "/accept") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, err := url.PathUnescape(strings.TrimSuffix(rest, "/accept"))
	if err != nil || id == "" || strings.Contains(id, "/") {
		writeErr(w, http.StatusBadRequest, "request id required")
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)).Decode(&body)
	req, err := s.acceptConnectRequest(id, relayURLFor(r), body.SessionID)
	switch {
	case err == nil:
	case errors.Is(err, errConnectReqNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, errDeviceNotFound), errors.Is(err, errDeviceRevoked):
		writeErr(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, errConnectReqClosed):
		writeErr(w, http.StatusConflict, err.Error())
		return
	default:
		log.Println("pairing: accept connect request:", err)
		writeErr(w, http.StatusInternalServerError, "failed to accept connect request")
		return
	}
	hostEventsPublish("connectionRequestUpdate", map[string]any{"requestId": req.ID, "status": req.Status})
	writeJSON(w, connectRequestJSON(*req))
}

func registerPairingRoutes(mux *http.ServeMux) {
	s := newPairingService(time.Now)
	// 所有配对端点都按 IP 限流，防止暴力猜码与滥用。
	mux.HandleFunc("/link-pair/v0/pairing", protectPublic(s.handlePairing))
	mux.HandleFunc("/link-pair/v0/pairing/claim", protectPublic(s.handlePairingClaim))
	mux.HandleFunc("/link-pair/v0/devices", protectPublic(s.handleDevices))
	mux.HandleFunc("/link-pair/v0/devices/", protectPublic(s.handleDeviceByID))
	mux.HandleFunc("/link-pair/v0/connect-requests", protectPublic(s.handleConnectRequests))
	mux.HandleFunc("/link-pair/v0/connect-requests/", protectPublic(s.handleConnectRequestByID))
	// host-events WebSocket：鉴权确认、在线状态与连接请求更新的实时推送。
	mux.HandleFunc("/link-pair/v0/host-events", protectPublic(handleHostEventsWS))
}
