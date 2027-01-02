// 从会话的某一步分叉：把该步及之前的对话复制到新会话，
// 不改动当前会话、文件或检查点。
// 来源：core/session/fork.ts
package session

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ForkSessionFromStepOptions 是分叉参数。
type ForkSessionFromStepOptions struct {
	SessionID    string
	StepID       string
	NewSessionID string
}

// ForkSessionFromStep 复制源会话到指定步骤为止的历史到新会话。
func ForkSessionFromStep(options ForkSessionFromStepOptions) (*core.Session, error) {
	sourceID := strings.TrimSpace(options.SessionID)
	stepID := strings.TrimSpace(options.StepID)
	if sourceID == "" {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.forkNeedsSessionID", nil))
	}
	if stepID == "" {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.forkNeedsStepID", nil))
	}
	source := LoadSessionByID(sourceID)
	if source == nil {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.unknownSession", map[string]any{"session": sourceID}))
	}
	targetIndex := -1
	for index := range source.History {
		if source.History[index].MessageID == stepID {
			targetIndex = index
			break
		}
	}
	if targetIndex < 0 {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.unknownStep", map[string]any{"step": stepID}))
	}
	newID := strings.TrimSpace(options.NewSessionID)
	if newID == "" {
		newID = uuid.NewString()
	}
	if err := AssertSessionID(newID); err != nil {
		return nil, err
	}
	history := make([]core.ChatHistoryItem, targetIndex+1)
	copy(history, source.History[:targetIndex+1])
	session := core.Session{
		SessionID:          newID,
		Title:              source.Title,
		WorkspaceDirectory: source.WorkspaceDirectory,
		History:            history,
		Usage:              cloneSessionUsage(emptySessionUsage()),
	}
	if session.WorkspaceDirectory == "" {
		session.WorkspaceDirectory, _ = os.Getwd()
	}
	if err := SessionStoreSingleton.EnsureSession(session, EnsureSessionOptions{Source: SourceCLI, PersistEmpty: true}); err != nil {
		return nil, err
	}
	return &session, nil
}
