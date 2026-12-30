// 文件说明：实现 OAuth 设备授权码（device code）在 SQLite 中的保存、查询、审批、消费与过期清理。
package store

import "database/sql"

// SaveDeviceCode 写入或更新一条设备授权码记录。
func (d *DB) SaveDeviceCode(dc DeviceCode) error {
	// 使用 device_code 主键执行 upsert，保持字段最新。
	_, err := d.db.Exec(`INSERT INTO oauth_device_codes(
			device_code, user_code, status, email, client_id, created_at, expires_at, approved_at, last_polled_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_code) DO UPDATE SET
			user_code = excluded.user_code,
			status = excluded.status,
			email = excluded.email,
			client_id = excluded.client_id,
			created_at = excluded.created_at,
			expires_at = excluded.expires_at,
			approved_at = excluded.approved_at,
			last_polled_at = excluded.last_polled_at`,
		dc.DeviceCode, dc.UserCode, dc.Status, dc.Email, dc.ClientID,
		dc.CreatedAt, dc.ExpiresAt, dc.ApprovedAt, dc.LastPolledAt)
	return err
}

// scanDeviceCode 从单行查询结果还原设备授权码记录。
func scanDeviceCode(scan func(dest ...any) error) (*DeviceCode, error) {
	var dc DeviceCode
	if err := scan(&dc.DeviceCode, &dc.UserCode, &dc.Status, &dc.Email, &dc.ClientID,
		&dc.CreatedAt, &dc.ExpiresAt, &dc.ApprovedAt, &dc.LastPolledAt); err != nil {
		return nil, err
	}
	return &dc, nil
}

// GetDeviceCode 按设备码查询记录，不存在时返回 nil, nil。
func (d *DB) GetDeviceCode(deviceCode string) (*DeviceCode, error) {
	row := d.db.QueryRow(`SELECT device_code, user_code, status, email, client_id,
		created_at, expires_at, approved_at, last_polled_at
		FROM oauth_device_codes WHERE device_code = ?`, deviceCode)
	dc, err := scanDeviceCode(row.Scan)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return dc, nil
}

// GetDeviceCodeByUserCode 按用户输入码查询记录，不存在时返回 nil, nil。
func (d *DB) GetDeviceCodeByUserCode(userCode string) (*DeviceCode, error) {
	row := d.db.QueryRow(`SELECT device_code, user_code, status, email, client_id,
		created_at, expires_at, approved_at, last_polled_at
		FROM oauth_device_codes WHERE user_code = ?`, userCode)
	dc, err := scanDeviceCode(row.Scan)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return dc, nil
}

// ApproveDeviceCode 在记录仍待确认且未过期时将其标记为已批准，返回是否更新成功。
func (d *DB) ApproveDeviceCode(userCode, email string, now int64) (bool, error) {
	// 条件更新保证同一授权码只能被批准一次。
	res, err := d.db.Exec(`UPDATE oauth_device_codes SET status = 'approved', email = ?, approved_at = ?
		WHERE user_code = ? AND status = 'pending' AND expires_at > ?`, email, now, userCode, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ConsumeDeviceCode 将已批准的授权码原子标记为已兑换，返回是否兑换成功。
func (d *DB) ConsumeDeviceCode(deviceCode string, now int64) (bool, error) {
	// 条件更新避免并发轮询重复签发令牌。
	res, err := d.db.Exec(`UPDATE oauth_device_codes SET status = 'consumed'
		WHERE device_code = ? AND status = 'approved' AND expires_at > ?`, deviceCode, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// TouchDeviceCodePoll 记录设备码最近一次轮询时间，用于判断轮询是否过快。
func (d *DB) TouchDeviceCodePoll(deviceCode string, now int64) error {
	// 仅更新轮询时间戳，不改变状态。
	_, err := d.db.Exec(`UPDATE oauth_device_codes SET last_polled_at = ? WHERE device_code = ?`, now, deviceCode)
	return err
}

// DeleteDeviceCode 删除指定设备码记录。
func (d *DB) DeleteDeviceCode(deviceCode string) error {
	// 按主键删除记录。
	_, err := d.db.Exec(`DELETE FROM oauth_device_codes WHERE device_code = ?`, deviceCode)
	return err
}

// DeleteExpiredDeviceCodes 清理所有已过期的设备授权码。
func (d *DB) DeleteExpiredDeviceCodes(now int64) error {
	// 过期记录无需保留，避免表持续增长。
	_, err := d.db.Exec(`DELETE FROM oauth_device_codes WHERE expires_at <= ?`, now)
	return err
}
