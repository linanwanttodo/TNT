// 文件说明：实现定时任务及其执行历史的数据库查询、保存、更新与删除操作。
package store

import (
	"database/sql"
	"errors"
)

// ListAutomations 返回按创建时间排序的全部定时任务。
func (d *DB) ListAutomations() ([]Automation, error) {
	// 按创建时间升序查询任务。
	rows, err := d.db.Query(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Automation{}
	for rows.Next() {
		// 扫描单条任务记录。
		var a Automation
		var enabled int
		if err := rows.Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.Enabled = enabled != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAutomation 按 ID 查询单个定时任务。
func (d *DB) GetAutomation(id string) (Automation, bool, error) {
	// 读取单行任务并判断是否存在。
	var a Automation
	var enabled int
	err := d.db.QueryRow(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		return Automation{}, false, nil
	}
	if err != nil {
		return Automation{}, false, err
	}
	a.Enabled = enabled != 0
	return a, true, nil
}

// SaveAutomation 写入或更新一条定时任务。
func (d *DB) SaveAutomation(a Automation) error {
	// 通过主键 upsert 保存任务定义。
	_, err := d.db.Exec(`INSERT INTO automations(id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, prompt = excluded.prompt, repo = excluded.repo,
			cron = excluded.cron, enabled = excluded.enabled, last_run = excluded.last_run,
			next_run = excluded.next_run, created_at = excluded.created_at, updated_at = excluded.updated_at`,
		a.ID, a.Name, a.Prompt, a.Repo, a.Cron, boolInt(a.Enabled), a.LastRun, a.NextRun, a.CreatedAt, a.UpdatedAt)
	return err
}

// UpdateAutomation 更新已存在的定时任务，不存在时返回 false。
func (d *DB) UpdateAutomation(a Automation) (bool, error) {
	// 仅在记录存在时更新全部字段。
	res, err := d.db.Exec(`UPDATE automations SET name = ?, prompt = ?, repo = ?, cron = ?, enabled = ?,
		last_run = ?, next_run = ?, created_at = ?, updated_at = ? WHERE id = ?`,
		a.Name, a.Prompt, a.Repo, a.Cron, boolInt(a.Enabled), a.LastRun, a.NextRun, a.CreatedAt, a.UpdatedAt, a.ID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteAutomation 删除任务及其执行历史，返回是否存在记录。
func (d *DB) DeleteAutomation(id string) (bool, error) {
	// 依赖外键级联删除对应的执行记录。
	res, err := d.db.Exec(`DELETE FROM automations WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DueAutomations 返回已到期且启用的定时任务。
func (d *DB) DueAutomations(nowMs int64) ([]Automation, error) {
	// 按下次执行时间筛选到期任务。
	rows, err := d.db.Query(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at
		FROM automations WHERE enabled = 1 AND next_run > 0 AND next_run <= ? ORDER BY next_run ASC`, nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Automation{}
	for rows.Next() {
		// 扫描单条到期任务。
		var a Automation
		var enabled int
		if err := rows.Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.Enabled = enabled != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAutomationRuns 返回指定任务的历史执行记录，按发生顺序排列。
func (d *DB) ListAutomationRuns(automationID string) ([]AutomationRun, error) {
	// 按位置字段顺序读取执行记录。
	rows, err := d.db.Query(`SELECT id, automation_id, session_id, trigger, status, error, started_at, finished_at
		FROM automation_runs WHERE automation_id = ? ORDER BY position ASC`, automationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutomationRun{}
	for rows.Next() {
		// 扫描单条执行记录。
		var r AutomationRun
		if err := rows.Scan(&r.ID, &r.AutomationID, &r.SessionID, &r.Trigger, &r.Status, &r.Error, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordAutomationRun 追加执行记录、裁剪历史并更新任务的上次与下次执行时间。
func (d *DB) RecordAutomationRun(automationID string, run AutomationRun, nextRun int64, keep int) (Automation, bool, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return Automation{}, false, err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 计算新记录的位置编号。
	var maxPos sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(position) FROM automation_runs WHERE automation_id = ?`, automationID).Scan(&maxPos); err != nil {
		return Automation{}, false, err
	}
	pos := 1
	if maxPos.Valid {
		pos = int(maxPos.Int64) + 1
	}
	// 写入新的执行记录。
	if _, err := tx.Exec(`INSERT INTO automation_runs(id, automation_id, position, session_id, trigger, status, error, started_at, finished_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, automationID, pos, run.SessionID, run.Trigger, run.Status, run.Error, run.StartedAt, run.FinishedAt); err != nil {
		return Automation{}, false, err
	}
	// 超出保留上限时删除最旧的记录。
	if keep > 0 {
		if _, err := tx.Exec(`DELETE FROM automation_runs WHERE automation_id = ? AND position <= ?`,
			automationID, pos-keep); err != nil {
			return Automation{}, false, err
		}
	}
	// 更新任务的上次执行时间与下次执行时间。
	if _, err := tx.Exec(`UPDATE automations SET last_run = ?, next_run = ? WHERE id = ?`,
		run.StartedAt, nextRun, automationID); err != nil {
		return Automation{}, false, err
	}
	// 读取更新后的任务用于返回。
	var a Automation
	var enabled int
	err = tx.QueryRow(`SELECT id, name, prompt, repo, cron, enabled, last_run, next_run, created_at, updated_at FROM automations WHERE id = ?`, automationID).
		Scan(&a.ID, &a.Name, &a.Prompt, &a.Repo, &a.Cron, &enabled, &a.LastRun, &a.NextRun, &a.CreatedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		if err := tx.Commit(); err != nil {
			return Automation{}, false, err
		}
		return Automation{}, false, nil
	}
	if err != nil {
		return Automation{}, false, err
	}
	a.Enabled = enabled != 0
	if err := tx.Commit(); err != nil {
		return Automation{}, false, err
	}
	return a, true, nil
}

// ErrNotExist 在更新不存在的任务时返回。
var ErrNotExist = errors.New("automation not found")
