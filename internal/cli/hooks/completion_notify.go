// 回合结束通知：按设置级联里的 notify 命令启动外部程序，并把结束载荷作为最后一个 argv 元素。
// 通知失败或超时只记日志，不影响已经完成的回答与退出码。
//
// 来源：extensions/cli/src/hooks/completionNotify.ts
package hooks

import (
	"encoding/json"
	"os/exec"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CompletionNotifyPayload 是通知命令最后一个 argv 元素收到 JSON 的载荷。
type CompletionNotifyPayload struct {
	Type                 string `json:"type"`
	SessionID            string `json:"sessionId"`
	LastAssistantMessage string `json:"lastAssistantMessage"`
}

// NotifyTimeoutMs 是通知命令等待的上限（毫秒）。
const NotifyTimeoutMs = 5000

// CurrentSessionID 返回当前会话 id。
// shortcut: core/session（batch 14.2）尚未落盘，先留注入点；接线后改为读取当前会话。
var CurrentSessionID = func() string { return "" }

// ConfiguredNotifyCommand 返回生效设置级联里的 notify 命令（可执行文件在首位）。
// 命令会被执行，所以未信任项目的设置不能设置它；后一层设置替换前一层。
func ConfiguredNotifyCommand(cwd, homeDir string) []string {
	parts, ok := settings.ReadSettingsStringArray("notify", cwd, homeDir, &settings.ReadSettingsStringArrayOptions{TrustedOnly: true})
	if ok && len(parts) > 0 {
		return parts
	}
	return nil
}

// BuildNotifyPayload 构造通知载荷，字段名与通知器契约一致。
func BuildNotifyPayload(lastAssistantMessage, sessionID string) CompletionNotifyPayload {
	return CompletionNotifyPayload{
		Type:                 "agent-turn-complete",
		SessionID:            sessionID,
		LastAssistantMessage: lastAssistantMessage,
	}
}

// NotifyChild 是通知子进程的最小接口（对应 Node 的 child 事件）。
type NotifyChild interface {
	Wait() error
	Kill() error
}

// RunCompletionNotifyOptions 是通知运行选项；Command 为 nil 时读设置级联。
type RunCompletionNotifyOptions struct {
	Command   []string
	SpawnFn   func(executable string, args []string) (NotifyChild, error)
	TimeoutMs *int
}

type commandNotifyChild struct {
	cmd *exec.Cmd
}

func (c commandNotifyChild) Wait() error { return c.cmd.Wait() }
func (c commandNotifyChild) Kill() error { return c.cmd.Process.Kill() }

// spawnNotifyCommand 以数组形式启动命令（不经 shell，JSON 载荷始终是数据）。
func spawnNotifyCommand(executable string, args []string) (NotifyChild, error) {
	cmd := exec.Command(executable, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return commandNotifyChild{cmd: cmd}, nil
}

// RunCompletionNotify 在回合结束后运行一次 notify 命令；不返回错误，也不向调用方抛出。
func RunCompletionNotify(lastAssistantMessage string, options RunCompletionNotifyOptions) {
	command := options.Command
	if command == nil {
		command = ConfiguredNotifyCommand("", "")
	}
	if len(command) == 0 {
		return
	}
	executable := command[0]
	args := append([]string{}, command[1:]...)
	payload := BuildNotifyPayload(lastAssistantMessage, CurrentSessionID())
	encoded, err := json.Marshal(payload)
	if err != nil {
		util.Logger.Debug("Completion notify failed:", err)
		return
	}
	args = append(args, string(encoded))

	spawnFn := options.SpawnFn
	if spawnFn == nil {
		spawnFn = spawnNotifyCommand
	}
	timeoutMs := NotifyTimeoutMs
	if options.TimeoutMs != nil {
		timeoutMs = *options.TimeoutMs
	}

	child, err := spawnFn(executable, args)
	if err != nil {
		util.Logger.Debug("Completion notify could not run:", err)
		return
	}
	done := make(chan struct{})
	go func() {
		_ = child.Wait()
		close(done)
	}()
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = child.Kill()
		util.Logger.Debug("Completion notify timed out and was stopped")
	}
}
