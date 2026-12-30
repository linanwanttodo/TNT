// 文件说明：实现 Hub 会话、轮次及相关元数据的整体读取与事务保存。
package store

import (
	"strconv"
)

// LoadSessions 读取全部会话、轮次以及 Hub 元数据。
func (d *DB) LoadSessions() (SessionState, error) {
	// 初始化返回结构，避免调用方处理 nil map。
	st := SessionState{Sessions: map[string]*Session{}, Order: []string{}}
	// 按 sort_order 读取会话，保持既有顺序。
	rows, err := d.db.Query(`SELECT id, title, repo, status, agent, model, is_archived, updated_at FROM sessions ORDER BY sort_order ASC`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		// 扫描单条会话记录。
		var s Session
		var archived int
		if err := rows.Scan(&s.ID, &s.Title, &s.Repo, &s.Status, &s.Agent, &s.Model, &archived, &s.UpdatedAt); err != nil {
			rows.Close()
			return st, err
		}
		s.IsArchived = archived != 0
		s.Turns = []Turn{}
		st.Sessions[s.ID] = &s
		st.Order = append(st.Order, s.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return st, err
	}
	rows.Close()
	// 读取全部轮次并按会话与位置归组。
	turnRows, err := d.db.Query(`SELECT session_id, id, role, text, created_at FROM turns ORDER BY session_id ASC, position ASC`)
	if err != nil {
		return st, err
	}
	defer turnRows.Close()
	for turnRows.Next() {
		// 扫描单条轮次并追加到所属会话。
		var sid string
		var t Turn
		if err := turnRows.Scan(&sid, &t.ID, &t.Role, &t.Text, &t.CreatedAt); err != nil {
			return st, err
		}
		if s := st.Sessions[sid]; s != nil {
			s.Turns = append(s.Turns, t)
		}
	}
	if err := turnRows.Err(); err != nil {
		return st, err
	}
	// 恢复 Hub 的会话编号。
	if value, ok, err := d.getMeta(nil, "hub_next_id"); err == nil && ok {
		if n, err := strconv.Atoi(value); err == nil {
			st.NextID = n
		}
	}
	// 恢复 Hub 的服务器事件序列号。
	if value, ok, err := d.getMeta(nil, "hub_server_seq"); err == nil && ok {
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			st.ServerSeq = n
		}
	}
	return st, nil
}

// SaveSessions 在单个事务中整体保存会话、轮次与 Hub 元数据。
func (d *DB) SaveSessions(st SessionState) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚整个保存过程。
	defer func() { _ = tx.Rollback() }()
	// 清空旧数据并依靠外键级联删除轮次。
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return err
	}
	// 计算会话写入顺序，确保 order 之外的会话也能落盘。
	order := make([]string, 0, len(st.Sessions))
	seen := map[string]bool{}
	for _, id := range st.Order {
		if st.Sessions[id] != nil && !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for id := range st.Sessions {
		if !seen[id] {
			order = append(order, id)
			seen[id] = true
		}
	}
	for idx, id := range order {
		s := st.Sessions[id]
		if s == nil {
			continue
		}
		// 写入会话主体。
		if _, err := tx.Exec(`INSERT INTO sessions(id, title, repo, status, agent, model, is_archived, updated_at, sort_order)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.Title, s.Repo, s.Status, s.Agent, s.Model, boolInt(s.IsArchived), s.UpdatedAt, idx); err != nil {
			return err
		}
		// 按顺序写入该会话的每条轮次。
		for pos, t := range s.Turns {
			if _, err := tx.Exec(`INSERT INTO turns(session_id, position, id, role, text, created_at)
				VALUES(?, ?, ?, ?, ?, ?)`, s.ID, pos, t.ID, t.Role, t.Text, t.CreatedAt); err != nil {
				return err
			}
		}
	}
	// 持久化 Hub 元数据。
	if err := d.setMeta(tx, "hub_next_id", strconv.Itoa(st.NextID)); err != nil {
		return err
	}
	if err := d.setMeta(tx, "hub_server_seq", strconv.FormatInt(st.ServerSeq, 10)); err != nil {
		return err
	}
	return tx.Commit()
}
