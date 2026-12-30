// 文件用途：SSH 传输层的两类错误类型与错误分类枚举。
// 来源：core/ssh/errors.ts
package ssh

// SshErrorCategory 是 SSH 失败的分类，决定调用方如何向用户说明。
type SshErrorCategory string

const (
	SshErrorAuth          SshErrorCategory = "auth"
	SshErrorHostKey       SshErrorCategory = "host-key"
	SshErrorNetwork       SshErrorCategory = "network"
	SshErrorAlreadyExists SshErrorCategory = "already-exists"
	SshErrorUnknown       SshErrorCategory = "unknown"
)

// SshDestinationError 表示目标字符串本身不合法（空、以 - 开头、含控制字符）。
type SshDestinationError struct {
	Message string
}

func (e *SshDestinationError) Error() string { return e.Message }

// SshMasterError 是带分类的连接失败；Category 对应 TS 的 category 字段。
type SshMasterError struct {
	Category SshErrorCategory
	Message  string
}

func (e *SshMasterError) Error() string { return e.Message }
