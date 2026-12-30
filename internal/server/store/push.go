// 文件说明：封装推送队列记录的数据库入队、查询与整体替换操作。
package store

// EnqueuePush 追加写入一条推送队列记录。
func (d *DB) EnqueuePush(rec PushRecord) error {
	// 若状态为空则默认为排队中。
	status := rec.Status
	if status == "" {
		status = "queued"
	}
	// 通过主键 upsert 保存推送记录。
	_, err := d.db.Exec(`INSERT INTO push_queue(id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at, devices, sent, failed, last_error)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET device_id = excluded.device_id, platform = excluded.platform,
			title = excluded.title, body = excluded.body, event = excluded.event, chat_id = excluded.chat_id,
			status = excluded.status, created_at = excluded.created_at, dispatched_at = excluded.dispatched_at,
			devices = excluded.devices, sent = excluded.sent, failed = excluded.failed, last_error = excluded.last_error`,
		rec.ID, rec.DeviceID, rec.Platform, rec.Title, rec.Body, rec.Event, rec.ChatID, status, rec.CreatedAt, rec.DispatchedAt,
		rec.Devices, rec.Sent, rec.Failed, rec.LastError)
	return err
}

// ListPushQueue 按入队顺序返回全部推送记录。
func (d *DB) ListPushQueue() ([]PushRecord, error) {
	// 使用 rowid 保持追加顺序。
	rows, err := d.db.Query(`SELECT id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at, devices, sent, failed, last_error
		FROM push_queue ORDER BY rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushRecord{}
	for rows.Next() {
		// 扫描单条推送记录。
		var rec PushRecord
		if err := rows.Scan(&rec.ID, &rec.DeviceID, &rec.Platform, &rec.Title, &rec.Body, &rec.Event, &rec.ChatID, &rec.Status, &rec.CreatedAt, &rec.DispatchedAt,
			&rec.Devices, &rec.Sent, &rec.Failed, &rec.LastError); err != nil {
			return nil, err
		}
		if rec.Status == "" {
			rec.Status = "queued"
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// SavePushQueue 用给定列表整体替换推送队列表内容。
func (d *DB) SavePushQueue(list []PushRecord) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 清空旧队列并按顺序重新写入。
	if _, err := tx.Exec(`DELETE FROM push_queue`); err != nil {
		return err
	}
	for _, rec := range list {
		// 写入单条推送记录。
		if _, err := tx.Exec(`INSERT INTO push_queue(id, device_id, platform, title, body, event, chat_id, status, created_at, dispatched_at, devices, sent, failed, last_error)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.DeviceID, rec.Platform, rec.Title, rec.Body, rec.Event, rec.ChatID, rec.Status, rec.CreatedAt, rec.DispatchedAt,
			rec.Devices, rec.Sent, rec.Failed, rec.LastError); err != nil {
			return err
		}
	}
	return tx.Commit()
}
