// 文件说明：实现配对设备、推送设备与配对码的数据库读取、保存和删除操作。
package store

// ListPairedDevices 返回全部已配对设备。
func (d *DB) ListPairedDevices() ([]PairedDevice, error) {
	// 仅读取 kind=paired 的设备记录。
	rows, err := d.db.Query(`SELECT id, display_name, platform, public_key, paired_at, last_seen, revoked FROM devices WHERE kind = 'paired' ORDER BY paired_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PairedDevice{}
	for rows.Next() {
		// 逐行还原配对设备字段。
		var dev PairedDevice
		var revoked int
		if err := rows.Scan(&dev.ID, &dev.DisplayName, &dev.Platform, &dev.PublicKey, &dev.PairedAt, &dev.LastSeen, &revoked); err != nil {
			return nil, err
		}
		dev.Revoked = revoked != 0
		out = append(out, dev)
	}
	return out, rows.Err()
}

// SavePairedDevices 用给定列表整体替换配对设备记录。
func (d *DB) SavePairedDevices(list []PairedDevice) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 删除旧的配对设备并重新写入。
	if _, err := tx.Exec(`DELETE FROM devices WHERE kind = 'paired'`); err != nil {
		return err
	}
	for _, dev := range list {
		// 写入单条配对设备记录。
		if _, err := tx.Exec(`INSERT OR REPLACE INTO devices(id, kind, display_name, platform, public_key, paired_at, last_seen, revoked)
			VALUES(?, 'paired', ?, ?, ?, ?, ?, ?)`,
			dev.ID, dev.DisplayName, dev.Platform, dev.PublicKey, dev.PairedAt, dev.LastSeen, boolInt(dev.Revoked)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListPushDevices 返回全部推送设备。
func (d *DB) ListPushDevices() ([]PushDevice, error) {
	// 仅读取 kind=push 的设备记录。
	rows, err := d.db.Query(`SELECT id, display_name, platform, token, last_seen, last_active_at FROM devices WHERE kind = 'push' ORDER BY last_seen DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushDevice{}
	for rows.Next() {
		// 逐行还原推送设备字段。
		var dev PushDevice
		if err := rows.Scan(&dev.DeviceID, &dev.DisplayName, &dev.Platform, &dev.Token, &dev.LastSeen, &dev.LastActiveAt); err != nil {
			return nil, err
		}
		out = append(out, dev)
	}
	return out, rows.Err()
}

// SavePushDevices 用给定列表整体替换推送设备记录。
func (d *DB) SavePushDevices(list []PushDevice) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 删除旧的推送设备并重新写入。
	if _, err := tx.Exec(`DELETE FROM devices WHERE kind = 'push'`); err != nil {
		return err
	}
	for _, dev := range list {
		// 使用设备 ID 作为主键写入记录。
		id := dev.DeviceID
		if _, err := tx.Exec(`INSERT OR REPLACE INTO devices(id, kind, display_name, platform, last_seen, token, last_active_at)
			VALUES(?, 'push', ?, ?, ?, ?, ?)`,
			id, dev.DisplayName, dev.Platform, dev.LastSeen, dev.Token, dev.LastActiveAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListPairingCodes 返回全部持久化的配对码。
func (d *DB) ListPairingCodes() ([]PairingCode, error) {
	// 按创建时间读取配对码。
	rows, err := d.db.Query(`SELECT code, status, created_at, expires_at, device_id FROM pairing_codes ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PairingCode{}
	for rows.Next() {
		// 还原单条配对码记录。
		var pc PairingCode
		if err := rows.Scan(&pc.Code, &pc.Status, &pc.CreatedAt, &pc.ExpiresAt, &pc.DeviceID); err != nil {
			return nil, err
		}
		out = append(out, pc)
	}
	return out, rows.Err()
}

// SavePairingCode 写入或更新一条配对码。
func (d *DB) SavePairingCode(pc PairingCode) error {
	// 使用 code 主键执行 upsert。
	_, err := d.db.Exec(`INSERT INTO pairing_codes(code, status, created_at, expires_at, device_id)
		VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(code) DO UPDATE SET status = excluded.status, created_at = excluded.created_at,
			expires_at = excluded.expires_at, device_id = excluded.device_id`,
		pc.Code, pc.Status, pc.CreatedAt, pc.ExpiresAt, pc.DeviceID)
	return err
}

// DeletePairingCode 删除指定配对码。
func (d *DB) DeletePairingCode(code string) error {
	// 按主键删除记录。
	_, err := d.db.Exec(`DELETE FROM pairing_codes WHERE code = ?`, code)
	return err
}
