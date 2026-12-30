// 文件说明：封装遥测批次与用户反馈的数据库写入与查询操作。
package store

// InsertTelemetry 写入一条清洗后的遥测批次负载。
func (d *DB) InsertTelemetry(installationID, payload string, receivedAt int64) error {
	// 追加写入遥测事件表。
	_, err := d.db.Exec(`INSERT INTO telemetry_events(installation_id, payload, received_at) VALUES(?, ?, ?)`,
		installationID, payload, receivedAt)
	return err
}

// ListTelemetryPayloads 按写入顺序返回全部遥测负载文本。
func (d *DB) ListTelemetryPayloads() ([]string, error) {
	// 按自增主键排序，保持原始批次顺序。
	rows, err := d.db.Query(`SELECT payload FROM telemetry_events ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		// 读取单条负载字符串。
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		out = append(out, payload)
	}
	return out, rows.Err()
}

// CountTelemetry 返回已入库的遥测批次数量。
func (d *DB) CountTelemetry() (int64, error) {
	// 统计遥测事件行数。
	var n int64
	err := d.db.QueryRow(`SELECT COUNT(*) FROM telemetry_events`).Scan(&n)
	return n, err
}

// InsertFeedback 写入一条用户反馈。
func (d *DB) InsertFeedback(entry FeedbackEntry) error {
	// 追加写入反馈表。
	_, err := d.db.Exec(`INSERT INTO feedback(received_at, comment, email, name, app_version, os, device)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		entry.ReceivedAt, entry.Comment, entry.Email, entry.Name, entry.AppVersion, entry.OS, entry.Device)
	return err
}
