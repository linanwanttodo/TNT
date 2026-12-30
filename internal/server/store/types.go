// 文件说明：定义存储层使用的数据结构，与 SQLite 各数据表字段一一对应。
package store

// User 对应 users 表中的账号记录。
type User struct {
	Email           string
	Name            string
	PasswordHash    string
	Plan            string
	Disabled        bool
	Verified        bool
	InstallationIDs []string
	CreatedAt       int64
}

// Turn 对应 turns 表中的单条会话消息。
type Turn struct {
	ID        string
	Role      string
	Text      string
	CreatedAt int64
}

// Session 对应 sessions 表以及它名下的 turns。
type Session struct {
	ID         string
	Title      string
	Repo       string
	Status     string
	Agent      string
	Model      string
	IsArchived bool
	UpdatedAt  int64
	Turns      []Turn
}

// SessionState 表示 Hub 需要整体读写的一组会话状态。
type SessionState struct {
	Sessions  map[string]*Session
	Order     []string
	NextID    int
	ServerSeq int64
}

// PairedDevice 对应 devices 表中 kind=paired 的配对设备。
type PairedDevice struct {
	ID          string
	DisplayName string
	Platform    string
	PublicKey   string
	PairedAt    int64
	LastSeen    int64
	Revoked     bool
}

// PushDevice 对应 devices 表中 kind=push 的推送设备。
type PushDevice struct {
	DeviceID     string
	DisplayName  string
	Platform     string
	Token        string
	LastSeen     int64
	LastActiveAt int64
}

// PairingCode 对应 pairing_codes 表中的配对码。
type PairingCode struct {
	Code      string
	Status    string
	CreatedAt int64
	ExpiresAt int64
	DeviceID  string
}

// DeviceCode 对应 oauth_device_codes 表中的一条 OAuth 设备授权码记录。
type DeviceCode struct {
	DeviceCode   string
	UserCode     string
	Status       string // pending / approved / consumed / denied
	Email        string
	ClientID     string
	CreatedAt    int64
	ExpiresAt    int64
	ApprovedAt   int64
	LastPolledAt int64
}

// TelemetryEvent 对应 telemetry_events 表中的一条原始遥测批次。
type TelemetryEvent struct {
	ID             int64
	InstallationID string
	Payload        string
	ReceivedAt     int64
}

// FeedbackEntry 对应 feedback 表中的一条反馈记录。
type FeedbackEntry struct {
	ReceivedAt int64
	Comment    string
	Email      string
	Name       string
	AppVersion string
	OS         string
	Device     string
}

// Automation 对应 automations 表中的定时任务。
type Automation struct {
	ID        string
	Name      string
	Prompt    string
	Repo      string
	Cron      string
	Enabled   bool
	LastRun   int64
	NextRun   int64
	CreatedAt int64
	UpdatedAt int64
}

// AutomationRun 对应 automation_runs 表中的一次执行记录。
type AutomationRun struct {
	ID           string
	AutomationID string
	SessionID    string
	Trigger      string
	Status       string
	Error        string
	StartedAt    int64
	FinishedAt   int64
}

// PushRecord 对应 push_queue 表中的一条推送记录。
type PushRecord struct {
	ID           string
	DeviceID     string
	Platform     string
	Title        string
	Body         string
	Event        string
	ChatID       string
	Status       string
	CreatedAt    int64
	DispatchedAt int64
	Devices      int
	Sent         int
	Failed       int
	LastError    string
}
