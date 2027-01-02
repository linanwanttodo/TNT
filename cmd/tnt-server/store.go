// 文件说明：封装服务端各类数据的持久化辅助逻辑与原子文件写入工具。
package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

func dataDir() string {
	if d := strings.TrimSpace(os.Getenv("BAREZEN_DATA_DIR")); d != "" {
		return d
	}
	return "data"
}

func dataPath(name string) string {
	return filepath.Join(dataDir(), name)
}

// 全局 SQLite 存储句柄，数据目录变化时自动切换。
var (
	appStoreMu  sync.Mutex
	appStoreDB  tntstore.Repository
	appStoreDir string
)

// appDB 返回当前数据目录对应的 SQLite 存储，首次调用时打开并迁移。
func appDB() tntstore.Repository {
	dir := dataDir()
	appStoreMu.Lock()
	defer appStoreMu.Unlock()
	// 数据目录未变化时复用已有连接。
	if appStoreDB != nil && appStoreDir == dir {
		return appStoreDB
	}
	// 切换数据目录时先关闭旧连接，避免 Windows 上句柄泄漏占用数据库文件。
	if appStoreDB != nil {
		_ = appStoreDB.Close()
		appStoreDB = nil
	}
	db, err := tntstore.Open(dir)
	if err != nil {
		log.Printf("server: open store: %v", err)
		return nil
	}
	appStoreDB = db
	appStoreDir = dir
	return appStoreDB
}

// closeStore 关闭全局 SQLite 存储连接并重置缓存，供优雅退出时调用。
func closeStore() error {
	appStoreMu.Lock()
	db := appStoreDB
	appStoreDB = nil
	appStoreDir = ""
	appStoreMu.Unlock()
	if db == nil {
		return nil
	}
	return db.Close()
}

func ensureDataDir() error {
	return os.MkdirAll(dataDir(), 0o755)
}

// hashPassword 使用 bcrypt 生成口令哈希（每次带随机盐），失败时回退到旧的 SHA-256。
func hashPassword(password string) string {
	if b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost); err == nil {
		return string(b)
	}
	return legacyPasswordHash(password)
}

// legacyPasswordPrefixes 列出历史上用于 SHA-256 哈希的前缀（品牌改名后新旧前缀都要能校验）。
var legacyPasswordPrefixes = []string{"tnt:", "barezen-link:", "barezen:", "air:"}

// legacyPasswordHash 返回当前前缀的旧 SHA-256 哈希（供新写入的回退路径与测试使用）。
func legacyPasswordHash(password string) string {
	sum := sha256.Sum256([]byte("tnt:" + password))
	return hex.EncodeToString(sum[:])
}

// legacyPasswordMatches 逐个尝试历史前缀的 SHA-256 哈希并与存储值做常量时间比较。
func legacyPasswordMatches(stored, password string) bool {
	for _, prefix := range legacyPasswordPrefixes {
		sum := sha256.Sum256([]byte(prefix + password))
		if subtle.ConstantTimeCompare([]byte(stored), []byte(hex.EncodeToString(sum[:]))) == 1 {
			return true
		}
	}
	return false
}

// passwordMatches 校验口令：bcrypt 哈希走 bcrypt，旧 SHA-256 / 明文走常量时间比较。
func (u *userRecord) passwordMatches(password string) bool {
	if u.PasswordHash != "" {
		if strings.HasPrefix(u.PasswordHash, "$2") {
			return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
		}
		return legacyPasswordMatches(u.PasswordHash, password)
	}
	return u.Password != "" && subtle.ConstantTimeCompare([]byte(u.Password), []byte(password)) == 1
}

// needsPasswordRehash 判断口令哈希是否为可升级的旧格式（非 bcrypt）。
func (u *userRecord) needsPasswordRehash() bool {
	return u.PasswordHash != "" && !strings.HasPrefix(u.PasswordHash, "$2")
}

func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// 旧版兼容 JSONL 日志：SQLite 已是权威存储，这些文件只按大小轮转兜底。
const (
	legacyJSONLMaxBytes = 25 * 1024 * 1024
	legacyJSONLMaxFiles = 2
)

func appendLegacyJSONL(name string, line []byte) error {
	if err := ensureDataDir(); err != nil {
		return err
	}
	path := dataPath(name)
	if info, err := os.Stat(path); err == nil && info.Size() > 0 && info.Size()+int64(len(line)) > legacyJSONLMaxBytes {
		_ = os.Remove(fmt.Sprintf("%s.%d", path, legacyJSONLMaxFiles-1))
		if legacyJSONLMaxFiles > 1 {
			_ = os.Rename(path, path+".1")
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(line)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// loadUsersFromDisk 从 SQLite 存储加载账号（首次打开会自动导入旧 users.json）。
func loadUsersFromDisk() {
	usersMu.Lock()
	defer usersMu.Unlock()
	db := appDB()
	if db == nil {
		return
	}
	list, err := db.ListUsers()
	if err != nil {
		return
	}
	for _, rec := range list {
		// 规范化邮箱并补齐历史默认字段。
		if rec.Email == "" {
			continue
		}
		u := &userRecord{
			Email:           strings.ToLower(strings.TrimSpace(rec.Email)),
			Name:            rec.Name,
			PasswordHash:    rec.PasswordHash,
			Plan:            rec.Plan,
			Disabled:        rec.Disabled,
			Verified:        rec.Verified,
			InstallationIDs: append([]string(nil), rec.InstallationIDs...),
			CreatedAt:       rec.CreatedAt,
		}
		if u.Plan == "" {
			u.Plan = "Free"
		}
		if u.CreatedAt == 0 {
			u.CreatedAt = time.Now().Unix()
		}
		users[u.Email] = u
	}
}

// saveUsersLocked 将账号写入 SQLite，并同步写出兼容用的 users.json。
func saveUsersLocked() error {
	list := make([]*userRecord, 0, len(users))
	for _, u := range users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Email < list[j].Email })
	// 转换为存储层账号列表。
	stored := make([]tntstore.User, 0, len(list))
	for _, u := range list {
		stored = append(stored, tntstore.User{
			Email: u.Email, Name: u.Name, PasswordHash: u.PasswordHash, Plan: u.Plan,
			Disabled: u.Disabled, Verified: u.Verified, InstallationIDs: u.InstallationIDs, CreatedAt: u.CreatedAt,
		})
	}
	if db := appDB(); db != nil {
		if err := db.SaveUsers(stored); err != nil {
			return err
		}
	}
	// 写出旧版 JSON 快照，兼容既有读取方。
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath("users.json"), append(b, '\n'))
}

func adminUsersSnapshot(q string) []*userRecord {
	q = strings.ToLower(strings.TrimSpace(q))
	usersMu.Lock()
	defer usersMu.Unlock()
	out := make([]*userRecord, 0, len(users))
	for _, u := range users {
		if q != "" {
			hay := strings.ToLower(u.Email + " " + u.Name + " " + u.Plan)
			if strings.Contains(hay, q) {
				out = append(out, u)
			}
			continue
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].Email < out[j].Email
	})
	return out
}

type versionInfo struct {
	Version     string         `json:"version"`
	Channel     string         `json:"channel,omitempty"`
	DownloadURL string         `json:"downloadUrl"`
	Notes       string         `json:"notes"`
	ForceUpdate bool           `json:"forceUpdate"`
	Platforms   map[string]any `json:"platforms,omitempty"`
	UpdatedAt   int64          `json:"updatedAt,omitempty"`
}

func defaultVersion() versionInfo {
	return versionInfo{Version: "0.2.0"}
}

func loadVersion() versionInfo {
	v := defaultVersion()
	b, err := os.ReadFile(dataPath("version.json"))
	if err != nil {
		return v
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return defaultVersion()
	}
	if strings.TrimSpace(v.Version) == "" {
		v.Version = "0.2.0"
	}
	return v
}

func saveVersion(v versionInfo) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath("version.json"), append(b, '\n'))
}

type pushDevice struct {
	DeviceID     string `json:"deviceId,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	Platform     string `json:"platform"`
	Token        string `json:"token,omitempty"`
	LastSeen     int64  `json:"lastSeen"`
	LastActiveAt int64  `json:"lastActiveAt,omitempty"`
}

var (
	pushMu             sync.Mutex
	pushLogMu          sync.Mutex
	pushQueueMu        sync.Mutex
	pushDevices        []pushDevice
	pushDevicesDataDir string
)

func pushMutex() *sync.Mutex { return &pushMu }

// loadPushDevicesLocked 从 SQLite 加载推送设备缓存，调用方需持有 pushMu。
func loadPushDevicesLocked() {
	dir := dataDir()
	if pushDevicesDataDir == dir {
		return
	}
	pushDevicesDataDir = dir
	pushDevices = nil
	db := appDB()
	if db == nil {
		return
	}
	list, err := db.ListPushDevices()
	if err != nil {
		return
	}
	// 转换为内存中的推送设备结构。
	for _, rec := range list {
		lastSeen := rec.LastSeen
		if lastSeen == 0 {
			lastSeen = rec.LastActiveAt
		}
		lastActive := rec.LastActiveAt
		if lastActive == 0 {
			lastActive = lastSeen
		}
		pushDevices = append(pushDevices, pushDevice{
			DeviceID: rec.DeviceID, DisplayName: rec.DisplayName, Platform: rec.Platform,
			Token: rec.Token, LastSeen: lastSeen, LastActiveAt: lastActive,
		})
	}
}

// savePushDevicesLocked 将推送设备写入 SQLite，并同步写出兼容用的 JSON 文件。
func savePushDevicesLocked() error {
	db := appDB()
	if db != nil {
		// 转换为存储层推送设备列表。
		stored := make([]tntstore.PushDevice, 0, len(pushDevices))
		for _, d := range pushDevices {
			stored = append(stored, tntstore.PushDevice{
				DeviceID: d.DeviceID, DisplayName: d.DisplayName, Platform: d.Platform,
				Token: d.Token, LastSeen: d.LastSeen, LastActiveAt: d.LastActiveAt,
			})
		}
		if err := db.SavePushDevices(stored); err != nil {
			return err
		}
	}
	// 写出旧版 JSON 快照。
	b, err := json.MarshalIndent(pushDevices, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath("push-devices.json"), append(b, '\n'))
}

func registerPushDevice(d pushDevice) pushDevice {
	pushMutex().Lock()
	defer pushMutex().Unlock()
	loadPushDevicesLocked()
	if d.LastSeen == 0 {
		d.LastSeen = d.LastActiveAt
	}
	if d.LastSeen == 0 {
		d.LastSeen = time.Now().Unix()
	}
	d.LastActiveAt = d.LastSeen
	if d.DeviceID == "" && d.Token != "" {
		d.DeviceID = "dev-" + randID(8)
	}
	if d.DisplayName == "" {
		d.DisplayName = d.DeviceID
	}
	if d.Platform == "" {
		d.Platform = "unknown"
	}
	for i := range pushDevices {
		matchesToken := d.Token != "" && pushDevices[i].Token == d.Token
		matchesID := d.DeviceID != "" && pushDevices[i].DeviceID == d.DeviceID
		if matchesToken || matchesID {
			if d.DisplayName != "" {
				pushDevices[i].DisplayName = d.DisplayName
			}
			if d.Platform != "" {
				pushDevices[i].Platform = d.Platform
			}
			if d.Token != "" {
				pushDevices[i].Token = d.Token
			}
			if pushDevices[i].DeviceID == "" {
				pushDevices[i].DeviceID = d.DeviceID
			}
			pushDevices[i].LastSeen = d.LastSeen
			pushDevices[i].LastActiveAt = d.LastSeen
			_ = savePushDevicesLocked()
			return pushDevices[i]
		}
	}
	pushDevices = append(pushDevices, d)
	_ = savePushDevicesLocked()
	return d
}

func listPushDevices() []pushDevice {
	pushMutex().Lock()
	defer pushMutex().Unlock()
	loadPushDevicesLocked()
	out := append([]pushDevice(nil), pushDevices...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastSeen != out[j].LastSeen {
			return out[i].LastSeen > out[j].LastSeen
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

type pushRecord struct {
	ID           string `json:"id"`
	DeviceID     string `json:"deviceId,omitempty"`
	Platform     string `json:"platform,omitempty"`
	Title        string `json:"title"`
	Body         string `json:"body"`
	Event        string `json:"event,omitempty"`
	ChatID       string `json:"chatId,omitempty"`
	Status       string `json:"status"`
	CreatedAt    int64  `json:"createdAt"`
	DispatchedAt int64  `json:"dispatchedAt,omitempty"`
	Devices      int    `json:"devices,omitempty"`
	Sent         int    `json:"sent,omitempty"`
	Failed       int    `json:"failed,omitempty"`
	LastError    string `json:"lastError,omitempty"`
}

// readPushQueueLocked 从 SQLite 读取全部推送记录，调用方需持有 pushQueueMu。
func readPushQueueLocked() []pushRecord {
	out := make([]pushRecord, 0)
	db := appDB()
	if db == nil {
		return out
	}
	list, err := db.ListPushQueue()
	if err != nil {
		return out
	}
	// 转换为内存中的推送记录结构。
	for _, rec := range list {
		status := rec.Status
		if status == "" {
			status = "queued"
		}
		out = append(out, pushRecord{
			ID: rec.ID, DeviceID: rec.DeviceID, Platform: rec.Platform, Title: rec.Title, Body: rec.Body,
			Event: rec.Event, ChatID: rec.ChatID, Status: status, CreatedAt: rec.CreatedAt, DispatchedAt: rec.DispatchedAt,
			Devices: rec.Devices, Sent: rec.Sent, Failed: rec.Failed, LastError: rec.LastError,
		})
	}
	return out
}

// writePushQueueLocked 将完整推送队列写入 SQLite，并同步写出兼容用的 JSONL。
func writePushQueueLocked(list []pushRecord) error {
	// 转换为存储层推送记录列表。
	stored := make([]tntstore.PushRecord, 0, len(list))
	for _, rec := range list {
		stored = append(stored, tntstore.PushRecord{
			ID: rec.ID, DeviceID: rec.DeviceID, Platform: rec.Platform, Title: rec.Title, Body: rec.Body,
			Event: rec.Event, ChatID: rec.ChatID, Status: rec.Status, CreatedAt: rec.CreatedAt, DispatchedAt: rec.DispatchedAt,
			Devices: rec.Devices, Sent: rec.Sent, Failed: rec.Failed, LastError: rec.LastError,
		})
	}
	if db := appDB(); db != nil {
		if err := db.SavePushQueue(stored); err != nil {
			return err
		}
	}
	// 写出旧版 JSONL 快照。
	var buf bytes.Buffer
	for _, rec := range list {
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return writeFileAtomic(dataPath("push-queue.jsonl"), buf.Bytes())
}

// enqueuePush 将新推送记录写入 SQLite 并追加到兼容 JSONL 文件。
func enqueuePush(rec pushRecord) (pushRecord, error) {
	pushQueueMu.Lock()
	defer pushQueueMu.Unlock()
	if rec.ID == "" {
		rec.ID = "push-" + randID(8)
	}
	if rec.Status == "" {
		rec.Status = "queued"
	}
	if rec.CreatedAt == 0 {
		rec.CreatedAt = time.Now().Unix()
	}
	if err := ensureDataDir(); err != nil {
		return rec, err
	}
	// 写入 SQLite 队列表。
	if db := appDB(); db != nil {
		if err := db.EnqueuePush(tntstore.PushRecord{
			ID: rec.ID, DeviceID: rec.DeviceID, Platform: rec.Platform, Title: rec.Title, Body: rec.Body,
			Event: rec.Event, ChatID: rec.ChatID, Status: rec.Status, CreatedAt: rec.CreatedAt, DispatchedAt: rec.DispatchedAt,
			Devices: rec.Devices, Sent: rec.Sent, Failed: rec.Failed, LastError: rec.LastError,
		}); err != nil {
			return rec, err
		}
	}
	// 追加到旧版 JSONL 文件供兼容读取。
	f, err := os.OpenFile(dataPath("push-queue.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return rec, err
	}
	defer f.Close()
	b, err := json.Marshal(rec)
	if err != nil {
		return rec, err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return rec, err
	}
	return rec, nil
}

// listPendingPushes 返回仍在排队中的推送记录。
func listPendingPushes() []pushRecord {
	pushQueueMu.Lock()
	defer pushQueueMu.Unlock()
	all := readPushQueueLocked()
	out := make([]pushRecord, 0, len(all))
	for _, rec := range all {
		if rec.Status == "queued" {
			out = append(out, rec)
		}
	}
	return out
}

// pushQueueCounts 返回推送总数与已发送数量。
func pushQueueCounts() (queuedTotal, dispatched int) {
	pushQueueMu.Lock()
	defer pushQueueMu.Unlock()
	for _, rec := range readPushQueueLocked() {
		if rec.Status == "dispatched" {
			dispatched++
		} else {
			queuedTotal++
		}
	}
	return queuedTotal + dispatched, dispatched
}

// repoConnection 表示一个外部代码仓库连接；访问令牌只以密文形式持久化。
type repoConnection struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	Owner       string `json:"owner"`
	Name        string `json:"name"`
	TokenCipher string `json:"tokenCipher,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
}

// repoConnectionView 是对外返回的仓库连接视图，绝不包含令牌密文或明文。
type repoConnectionView struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	HasToken  bool   `json:"hasToken"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

func (c repoConnection) view() repoConnectionView {
	return repoConnectionView{
		ID:        c.ID,
		Provider:  c.Provider,
		Owner:     c.Owner,
		Name:      c.Name,
		HasToken:  c.TokenCipher != "",
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
}

var reposMu sync.Mutex

// loadRepoConnectionsLocked 从 repos.json 读取仓库连接，调用方需持有 reposMu。
func loadRepoConnectionsLocked() []repoConnection {
	list := []repoConnection{}
	b, err := os.ReadFile(dataPath("repos.json"))
	if err != nil {
		return list
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return []repoConnection{}
	}
	if list == nil {
		list = []repoConnection{}
	}
	return list
}

// saveRepoConnectionsLocked 将仓库连接原子写入 repos.json，调用方需持有 reposMu。
func saveRepoConnectionsLocked(list []repoConnection) error {
	if list == nil {
		list = []repoConnection{}
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(dataPath("repos.json"), append(b, '\n'))
}

// listRepoConnections 返回按创建时间排序的仓库连接副本。
func listRepoConnections() []repoConnection {
	reposMu.Lock()
	defer reposMu.Unlock()
	list := loadRepoConnectionsLocked()
	out := append([]repoConnection(nil), list...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// upsertRepoConnection 新增或更新仓库连接；相同 provider/owner/name 时复用原记录。
func upsertRepoConnection(provider, owner, name, tokenCipher string) (repoConnection, error) {
	reposMu.Lock()
	defer reposMu.Unlock()
	list := loadRepoConnectionsLocked()
	now := time.Now().Unix()
	for i := range list {
		same := list[i].Provider == provider &&
			strings.EqualFold(list[i].Owner, owner) &&
			strings.EqualFold(list[i].Name, name)
		if !same {
			continue
		}
		list[i].Owner = owner
		list[i].Name = name
		if tokenCipher != "" {
			list[i].TokenCipher = tokenCipher
		}
		list[i].UpdatedAt = now
		if err := saveRepoConnectionsLocked(list); err != nil {
			return repoConnection{}, err
		}
		return list[i], nil
	}
	conn := repoConnection{
		ID:          "repo-" + randID(8),
		Provider:    provider,
		Owner:       owner,
		Name:        name,
		TokenCipher: tokenCipher,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	list = append(list, conn)
	if err := saveRepoConnectionsLocked(list); err != nil {
		return repoConnection{}, err
	}
	return conn, nil
}

// deleteRepoConnection 按 id 删除仓库连接，返回是否命中记录。
func deleteRepoConnection(id string) bool {
	reposMu.Lock()
	defer reposMu.Unlock()
	list := loadRepoConnectionsLocked()
	out := make([]repoConnection, 0, len(list))
	found := false
	for _, c := range list {
		if c.ID == id {
			found = true
			continue
		}
		out = append(out, c)
	}
	if !found {
		return false
	}
	_ = saveRepoConnectionsLocked(out)
	return true
}

// deleteRepoConnectionByKey 按 provider/owner/name 删除仓库连接。
func deleteRepoConnectionByKey(provider, owner, name string) bool {
	reposMu.Lock()
	defer reposMu.Unlock()
	list := loadRepoConnectionsLocked()
	out := make([]repoConnection, 0, len(list))
	found := false
	for _, c := range list {
		same := c.Provider == provider &&
			strings.EqualFold(c.Owner, owner) &&
			strings.EqualFold(c.Name, name)
		if same {
			found = true
			continue
		}
		out = append(out, c)
	}
	if !found {
		return false
	}
	_ = saveRepoConnectionsLocked(out)
	return true
}
