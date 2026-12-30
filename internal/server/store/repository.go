// 文件说明：定义存储层统一的仓库接口，并根据环境变量选择 SQLite 或 PostgreSQL 后端。
package store

import (
	"os"
	"strings"
)

// Repository 抽象服务端与 Hub 需要的全部持久化操作，SQLite 与 PostgreSQL 各自实现同一套语义。
type Repository interface {
	Close() error

	// 账号相关操作。
	ListUsers() ([]User, error)
	SaveUsers(list []User) error

	// Hub 会话与轮次相关操作。
	LoadSessions() (SessionState, error)
	SaveSessions(st SessionState) error
	SearchSessions(query string) ([]SearchHit, error)

	// 设备、推送设备与配对码相关操作。
	ListPairedDevices() ([]PairedDevice, error)
	SavePairedDevices(list []PairedDevice) error
	ListPushDevices() ([]PushDevice, error)
	SavePushDevices(list []PushDevice) error
	ListPairingCodes() ([]PairingCode, error)
	SavePairingCode(pc PairingCode) error
	DeletePairingCode(code string) error

	// OAuth 设备授权码相关操作。
	SaveDeviceCode(dc DeviceCode) error
	GetDeviceCode(deviceCode string) (*DeviceCode, error)
	GetDeviceCodeByUserCode(userCode string) (*DeviceCode, error)
	ApproveDeviceCode(userCode, email string, now int64) (bool, error)
	ConsumeDeviceCode(deviceCode string, now int64) (bool, error)
	TouchDeviceCodePoll(deviceCode string, now int64) error
	DeleteDeviceCode(deviceCode string) error
	DeleteExpiredDeviceCodes(now int64) error

	// 推送队列相关操作。
	EnqueuePush(rec PushRecord) error
	ListPushQueue() ([]PushRecord, error)
	SavePushQueue(list []PushRecord) error

	// 遥测与反馈相关操作。
	InsertTelemetry(installationID, payload string, receivedAt int64) error
	ListTelemetryPayloads() ([]string, error)
	CountTelemetry() (int64, error)
	InsertFeedback(entry FeedbackEntry) error

	// 定时任务及执行历史相关操作。
	ListAutomations() ([]Automation, error)
	GetAutomation(id string) (Automation, bool, error)
	SaveAutomation(a Automation) error
	UpdateAutomation(a Automation) (bool, error)
	DeleteAutomation(id string) (bool, error)
	DueAutomations(nowMs int64) ([]Automation, error)
	ListAutomationRuns(automationID string) ([]AutomationRun, error)
	RecordAutomationRun(automationID string, run AutomationRun, nextRun int64, keep int) (Automation, bool, error)
}

// 编译期检查两种后端都实现了 Repository 接口。
var (
	_ Repository = (*DB)(nil)
	_ Repository = (*Postgres)(nil)
)

// 环境变量名：设置后启用 PostgreSQL，未设置时默认使用 SQLite。
const databaseURLEnv = "BAREZEN_DATABASE_URL"

// Open 根据 BAREZEN_DATABASE_URL 打开对应的存储后端，未设置时回退到指定目录下的 SQLite。
func Open(dir string) (Repository, error) {
	if dsn := strings.TrimSpace(os.Getenv(databaseURLEnv)); dsn != "" {
		return OpenPostgres(dsn)
	}
	return openSQLite(dir)
}
