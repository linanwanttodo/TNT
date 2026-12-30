// 只追加的 JSONL 运行账本：一行一个事件，与 CLI 的 JSONL 存储约定一致。
// 写入是同步追加，崩溃最多丢在飞的那一行，读取侧容忍它。
//
// 来源：core/workflow/ledger.ts
package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// JSONLLedger 把事件逐行追加到文件。
type JSONLLedger struct {
	filePath       string
	mu             sync.Mutex
	directoryReady bool
}

// CreateJSONLLedger 创建一个写向 filePath 的 JSONL 账本。
func CreateJSONLLedger(filePath string) *JSONLLedger {
	return &JSONLLedger{filePath: filePath}
}

// Append 追加一个事件（写入时带上 runId）。
func (l *JSONLLedger) Append(event WorkflowEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.directoryReady {
		if err := os.MkdirAll(filepath.Dir(l.filePath), 0o755); err == nil {
			l.directoryReady = true
		}
		// mkdir 失败会在下面的 append 上暴露。
	}
	data, err := json.Marshal(event)
	if err != nil {
		// 事件都是自己的结构体，理论上不会失败；失败了也不该打断运行。
		return
	}
	file, err := os.OpenFile(l.filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = file.Write(append(data, '\n'))
	_ = file.Close()
}

// ReadWorkflowLedger 读回 JSONL 账本。文件不存在返回空切片；空行或损坏行
// （例如写了一半的最后一行）被跳过。
func ReadWorkflowLedger(filePath string) []WorkflowEvent {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return []WorkflowEvent{}
	}
	events := []WorkflowEvent{}
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
			continue
		}
		if _, ok := raw["type"].(string); !ok {
			continue
		}
		var event WorkflowEvent
		if err := json.Unmarshal([]byte(trimmed), &event); err != nil {
			continue
		}
		events = append(events, event)
	}
	return events
}
