// 文件用途：按会话记住已交付的复审意见，供下一次复审去重（内存态）。
// 来源：core/advisor/advisorStore.ts
package advisor

import "sync"

// deliveredBySession 是会话键到已交付意见的有界列表。
var deliveredBySession = struct {
	sync.Mutex
	notes map[string][]AdvisorNote
}{notes: map[string][]AdvisorNote{}}

// maxRememberedNotes 是每个会话保留的意见条数上限。
const maxRememberedNotes = 64

// SessionKey 归一化会话键（空会话）为 key。
func SessionKey(sessionID string) string {
	if sessionID == "" {
		return "default"
	}
	return sessionID
}

// DeliveredNotes 返回该会话已交付的意见列表。
func DeliveredNotes(sessionID string) []AdvisorNote {
	deliveredBySession.Lock()
	defer deliveredBySession.Unlock()
	notes := deliveredBySession.notes[SessionKey(sessionID)]
	if len(notes) == 0 {
		return []AdvisorNote{}
	}
	return append([]AdvisorNote(nil), notes...)
}

// RememberDeliveredNotes 记录一次复审交付的意见，便于下次复审去重。
func RememberDeliveredNotes(sessionID string, notes []AdvisorNote) {
	if len(notes) == 0 {
		return
	}
	deliveredBySession.Lock()
	defer deliveredBySession.Unlock()
	key := SessionKey(sessionID)
	merged := append(deliveredBySession.notes[key], notes...)
	if len(merged) > maxRememberedNotes {
		merged = merged[len(merged)-maxRememberedNotes:]
	}
	deliveredBySession.notes[key] = append([]AdvisorNote(nil), merged...)
}

// ClearDeliveredNotes 忘记该会话的意见（会话结束或被替换时调用）。
func ClearDeliveredNotes(sessionID string) {
	deliveredBySession.Lock()
	defer deliveredBySession.Unlock()
	delete(deliveredBySession.notes, SessionKey(sessionID))
}
