// 会话持久化接缝：保持旧 HistoryManager 的形状（save/load/list/delete/clearAll），
// 实际工作由追加式 store 完成。
// 来源：core/session/historyAdapter.ts
package session

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ListHistoryOptions 是列表过滤参数。
type ListHistoryOptions struct {
	WorkspaceDirectory string
	Limit              int
	Offset             int
}

// HistoryAdapter 是会话读写接口。
type HistoryAdapter interface {
	Save(session core.Session) error
	Load(sessionID string) (core.Session, error)
	List(options ListHistoryOptions) []core.BaseSessionMetadata
	Delete(sessionID string)
	ClearAll()
}

type storeHistoryAdapter struct{}

// HistoryAdapterInstance 是默认适配器实现。
var HistoryAdapterInstance HistoryAdapter = storeHistoryAdapter{}

func (storeHistoryAdapter) Save(session core.Session) error {
	SessionStoreSingleton.Sync(session)
	return nil
}

func (storeHistoryAdapter) Load(sessionID string) (core.Session, error) {
	loaded := SessionStoreSingleton.Load(sessionID)
	if loaded == nil {
		return core.Session{}, fmt.Errorf("Session %s does not exist", sessionID)
	}
	return loaded.Session, nil
}

func (storeHistoryAdapter) List(options ListHistoryOptions) []core.BaseSessionMetadata {
	listOptions := SessionStoreListOptions{Limit: options.Limit, Offset: options.Offset}
	if options.WorkspaceDirectory != "" {
		cwd := options.WorkspaceDirectory
		listOptions.Cwd = &cwd
	}
	metas := SessionStoreSingleton.List(listOptions)
	result := make([]core.BaseSessionMetadata, 0, len(metas))
	for _, meta := range metas {
		result = append(result, meta.BaseSessionMetadata)
	}
	return result
}

func (storeHistoryAdapter) Delete(sessionID string) {
	SessionStoreSingleton.Delete(sessionID, false)
}

func (storeHistoryAdapter) ClearAll() {
	SessionStoreSingleton.ClearAll()
}
