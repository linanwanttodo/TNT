// 文件说明：封装用户账号表的查询、整体保存与整数字符串转换工具。
package store

import (
	"encoding/json"
	"strconv"
)

// ListUsers 返回按邮箱排序的全部账号。
func (d *DB) ListUsers() ([]User, error) {
	// 查询账号并按邮箱升序返回。
	rows, err := d.db.Query(`SELECT email, name, password_hash, plan, disabled, verified, installation_ids, created_at FROM users ORDER BY email ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		// 逐行扫描并还原安装标识列表。
		var u User
		var disabled, verified int
		var rawIDs string
		if err := rows.Scan(&u.Email, &u.Name, &u.PasswordHash, &u.Plan, &disabled, &verified, &rawIDs, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Disabled = disabled != 0
		u.Verified = verified != 0
		_ = json.Unmarshal([]byte(rawIDs), &u.InstallationIDs)
		out = append(out, u)
	}
	return out, rows.Err()
}

// SaveUsers 用给定列表整体替换 users 表内容。
func (d *DB) SaveUsers(list []User) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	// 失败时回滚事务。
	defer func() { _ = tx.Rollback() }()
	// 清空旧记录后重新写入完整列表。
	if _, err := tx.Exec(`DELETE FROM users`); err != nil {
		return err
	}
	for _, u := range list {
		// 序列化安装标识列表。
		ids := u.InstallationIDs
		if ids == nil {
			ids = []string{}
		}
		rawIDs, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		// 写入单条账号记录。
		if _, err := tx.Exec(`INSERT OR REPLACE INTO users(email, name, password_hash, plan, disabled, verified, installation_ids, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			u.Email, u.Name, u.PasswordHash, u.Plan, boolInt(u.Disabled), boolInt(u.Verified), string(rawIDs), u.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// intString 将整数转为十进制字符串。
func intString(v int) string {
	return strconv.Itoa(v)
}

// int64String 将 64 位整数转为十进制字符串。
func int64String(v int64) string {
	return strconv.FormatInt(v, 10)
}
