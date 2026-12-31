// 会话级指令源哈希：记住本会话已经注入过哪些指令源，跨轮与恢复会话后只发变化项。
package session

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

// RenderInstructionDelta 用当前会话记住的哈希渲染本轮指令源增量并写回会话：
// 首次注入全部来源，之后只返回变化与移除项，未变化来源不产生任何文本。
func RenderInstructionDelta(sources []prompt.RuleSource) prompt.InstructionDelta {
	current := GetSessionManager().GetCurrentSession()
	tracker := &prompt.InstructionSourceTracker{
		Hashes:  current.InstructionSourceHashes,
		Started: current.InstructionSourcesSent,
	}
	delta := tracker.Render(sources)
	hashes := make(map[string]string, len(tracker.Hashes))
	for id, hash := range tracker.Hashes {
		hashes[id] = hash
	}
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.InstructionSourceHashes = hashes
		session.InstructionSourcesSent = tracker.Started
	})
	return delta
}

// ResetInstructionSources 让下一次渲染重新注入全部指令源（历史重写或压缩后调用）。
func ResetInstructionSources() {
	GetSessionManager().UpdateCurrent(func(session *core.Session) {
		session.InstructionSourceHashes = nil
		session.InstructionSourcesSent = false
	})
}
