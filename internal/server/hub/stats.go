// 文件说明：提供 Hub 会话统计能力，用于返回活跃会话数与会话总数。
package hub

// SessionStats 统计处于活跃状态（运行中或等待输入）的会话数量，
// 同时返回 Hub 已知的会话总数。
func (h *Hub) SessionStats() (active, total int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// 遍历所有会话：跳过空记录并累计总数，再按状态判断是否计入活跃数。
	for _, s := range h.sessions {
		if s == nil {
			continue
		}
		total++
		switch s.Status {
		case "running", "waiting_for_input", "active":
			active++
		}
	}
	return active, total
}
