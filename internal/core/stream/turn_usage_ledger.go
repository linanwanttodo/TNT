// 回合用量账本：按会话记录当前回合每轮的 token、缓存与成本，
// 并为并行委托的每个 agent 维护独立一行，互不混账。
//
// 来源：core/stream/turnUsageLedger.ts
package stream

import "sync"

var (
	ledgerMu               sync.Mutex
	turnUsageBySession     = map[string]TurnUsageSnapshot{}
	lastTurnUsageBySession = map[string]TurnUsageSnapshot{}
	// agentTurnUsage 为每个委托 agent 维护一行，键为 AgentRowKeyOf 的维度拼接结果。
	agentTurnUsage = map[string]TurnUsageSnapshot{}
)

// CurrentEngineSessionIDHook 返回当前引擎会话 id；outside session 返回空串。
var CurrentEngineSessionIDHook = func() string { return "" }

func ledgerSessionKey() string {
	defer func() { _ = recover() }()
	return CurrentEngineSessionIDHook()
}

// EmptyRow 返回空用量行。
func EmptyRow() TurnUsageSnapshot {
	return TurnUsageSnapshot{}
}

// BeginTurnUsage 标记用户回合开始，重置本轮账本。
func BeginTurnUsage() {
	key := ledgerSessionKey()
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	turnUsageBySession[key] = EmptyRow()
	for k := range agentTurnUsage {
		delete(agentTurnUsage, k)
	}
}

// AddTurnRound 把一轮 provider 用量合入主行或某个 agent 行。
// agentKey 为空字符串表示主行。
func AddTurnRound(agentKey string, update func(row TurnUsageSnapshot) TurnUsageSnapshot) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	if agentKey != "" {
		agentTurnUsage[agentKey] = update(agentTurnUsage[agentKey])
		return
	}
	key := ledgerSessionKey()
	turnUsageBySession[key] = update(turnUsageBySession[key])
}

// AgentRowDims 是委托 agent 行的维度。
type AgentRowDims struct {
	AgentType *string
	SessionID *string
}

// AgentRowKeyOf 返回某个 agent 行的键；两维都未提供时返回空串（主行）。
func AgentRowKeyOf(dims AgentRowDims) string {
	if dims.AgentType == nil && dims.SessionID == nil {
		return ""
	}
	agentType := ""
	if dims.AgentType != nil {
		agentType = *dims.AgentType
	}
	sessionID := ""
	if dims.SessionID != nil {
		sessionID = *dims.SessionID
	}
	return agentType + "|" + sessionID
}

// EndTurnUsage 回合结束：读取一次账本并清空，同时记为上一回合账本。
func EndTurnUsage() *TurnUsageSnapshot {
	key := ledgerSessionKey()
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	snapshot, ok := turnUsageBySession[key]
	delete(turnUsageBySession, key)
	if !ok {
		return nil
	}
	lastTurnUsageBySession[key] = snapshot
	copied := snapshot
	return &copied
}

// PeekTurnUsage 读取进行中回合的账本（流式渲染用）。
func PeekTurnUsage() *TurnUsageSnapshot {
	key := ledgerSessionKey()
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	snapshot, ok := turnUsageBySession[key]
	if !ok {
		return nil
	}
	copied := snapshot
	return &copied
}

// PeekTurnUsageRows 返回所有至少记录过一轮的账本行。
func PeekTurnUsageRows() []TurnUsageSnapshot {
	key := ledgerSessionKey()
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	rows := []TurnUsageSnapshot{}
	if turnUsage, ok := turnUsageBySession[key]; ok && turnUsage.Rounds > 0 {
		rows = append(rows, turnUsage)
	}
	for _, row := range agentTurnUsage {
		rows = append(rows, row)
	}
	return rows
}

// GetLastTurnUsage 返回上一回合已关闭的账本（页脚继续显示成本）。
func GetLastTurnUsage() *TurnUsageSnapshot {
	key := ledgerSessionKey()
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	snapshot, ok := lastTurnUsageBySession[key]
	if !ok {
		return nil
	}
	copied := snapshot
	return &copied
}
