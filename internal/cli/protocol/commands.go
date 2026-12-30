// 引擎的输入词汇：界面提交一条命令，会话控制器将其转为一次运行、一次中断
// 或对一个待处理交互的回答。
//
// 来源：extensions/cli/src/protocol/commands.ts
package protocol

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"time"
)

// 命令类型常量。
const (
	CommandPromptSubmit      = "prompt.submit"
	CommandTurnInterrupt     = "turn.interrupt"
	CommandPermissionRespond = "permission.respond"
	CommandQuestionRespond   = "question.respond"
	CommandSessionLoad       = "session.load"
	CommandSessionFork       = "session.fork"
)

// AgentCommand 是一条引擎命令（TS 联合类型的扁平 Go 表示）。
type AgentCommand struct {
	// CommandID 对每次提交稳定，重试的传输不会把它执行两次。
	CommandID string `json:"commandId"`
	SessionID string `json:"sessionId"`
	Timestamp int64  `json:"timestamp"`
	Type      string `json:"type"`

	// prompt.submit
	Prompt string `json:"prompt,omitempty"`
	// Images 按占位符索引的 base64 图片载荷。
	Images   map[string]string `json:"images,omitempty"`
	MaxSteps *int              `json:"maxSteps,omitempty"`

	// turn.interrupt
	Reason string `json:"reason,omitempty"`

	// permission.respond
	RequestID string `json:"requestId,omitempty"`
	Approved  *bool  `json:"approved,omitempty"`
	Remember  *bool  `json:"remember,omitempty"`

	// question.respond
	Answer         string `json:"answer,omitempty"`
	IsCustomAnswer *bool  `json:"isCustomAnswer,omitempty"`

	// session.fork
	FromTurnID string `json:"fromTurnId,omitempty"`
}

// AgentCommandInput 是缺少信封字段（由控制器补齐）的命令。
type AgentCommandInput struct {
	Type       string
	Prompt     string
	Images     map[string]string
	MaxSteps   *int
	Reason     string
	RequestID  string
	Approved   *bool
	Remember   *bool
	Answer     string
	IsCustom   bool
	FromTurnID string
}

// CreateCommandID 生成 `cmd-<now>-<8 位 base36>` 形式的命令 id。
func CreateCommandID(now func() int64) string {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return fmt.Sprintf("cmd-%d-%s", now(), randomBase36(8))
}

func randomBase36(length int) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, length)
	max := big.NewInt(int64(len(alphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			out[i] = alphabet[0]
			continue
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out)
}
