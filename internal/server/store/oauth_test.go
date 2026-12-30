// 文件说明：测试设备授权码在 SQLite 中的保存、查询、审批、消费与过期清理。
package store

import "testing"

// TestDeviceCodeLifecycle 验证设备授权码从待确认到批准、消费及清理的完整状态流转。
func TestDeviceCodeLifecycle(t *testing.T) {
	dir := t.TempDir()
	db, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	now := int64(1000)
	dc := DeviceCode{
		DeviceCode: "device-1",
		UserCode:   "ABCDEFGH",
		Status:     "pending",
		ClientID:   "cli-1",
		CreatedAt:  now,
		ExpiresAt:  now + 600,
	}
	if err := db.SaveDeviceCode(dc); err != nil {
		t.Fatalf("save device code: %v", err)
	}
	// 按设备码与用户码均可查出记录。
	got, err := db.GetDeviceCode("device-1")
	if err != nil || got == nil || got.UserCode != "ABCDEFGH" || got.Status != "pending" {
		t.Fatalf("GetDeviceCode = %+v, err=%v", got, err)
	}
	byUser, err := db.GetDeviceCodeByUserCode("ABCDEFGH")
	if err != nil || byUser == nil || byUser.DeviceCode != "device-1" {
		t.Fatalf("GetDeviceCodeByUserCode = %+v, err=%v", byUser, err)
	}
	if missing, err := db.GetDeviceCode("nope"); err != nil || missing != nil {
		t.Fatalf("不存在的记录应返回 nil, nil: %+v, %v", missing, err)
	}

	// 未批准前不能消费。
	if ok, err := db.ConsumeDeviceCode("device-1", now+10); err != nil || ok {
		t.Fatalf("未批准消费应失败: ok=%v err=%v", ok, err)
	}
	// 已过期记录不能批准。
	if ok, err := db.ApproveDeviceCode("ABCDEFGH", "u@example.com", now+601); err != nil || ok {
		t.Fatalf("过期记录批准应失败: ok=%v err=%v", ok, err)
	}
	// 有效期内批准成功，且只能批准一次。
	if ok, err := db.ApproveDeviceCode("ABCDEFGH", "u@example.com", now+10); err != nil || !ok {
		t.Fatalf("approve failed: ok=%v err=%v", ok, err)
	}
	if ok, err := db.ApproveDeviceCode("ABCDEFGH", "other@example.com", now+11); err != nil || ok {
		t.Fatalf("重复批准应失败: ok=%v err=%v", ok, err)
	}
	got, _ = db.GetDeviceCode("device-1")
	if got == nil || got.Status != "approved" || got.Email != "u@example.com" || got.ApprovedAt != now+10 {
		t.Fatalf("approved record = %+v", got)
	}
	// 已批准记录只能消费一次。
	if ok, err := db.ConsumeDeviceCode("device-1", now+20); err != nil || !ok {
		t.Fatalf("consume failed: ok=%v err=%v", ok, err)
	}
	if ok, err := db.ConsumeDeviceCode("device-1", now+21); err != nil || ok {
		t.Fatalf("重复消费应失败: ok=%v err=%v", ok, err)
	}
	// 记录轮询时间。
	if err := db.TouchDeviceCodePoll("device-1", now+30); err != nil {
		t.Fatalf("touch poll: %v", err)
	}
	got, _ = db.GetDeviceCode("device-1")
	if got == nil || got.LastPolledAt != now+30 || got.Status != "consumed" {
		t.Fatalf("polled record = %+v", got)
	}

	// 过期清理只删除已过期记录。
	if err := db.SaveDeviceCode(DeviceCode{DeviceCode: "device-2", UserCode: "ZZZZZZZZ", Status: "pending", CreatedAt: now, ExpiresAt: now + 5}); err != nil {
		t.Fatalf("save second device code: %v", err)
	}
	if err := db.DeleteExpiredDeviceCodes(now + 6); err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if rec, err := db.GetDeviceCode("device-2"); err != nil || rec != nil {
		t.Fatalf("过期记录应被删除: %+v err=%v", rec, err)
	}
	if rec, err := db.GetDeviceCode("device-1"); err != nil || rec == nil {
		t.Fatalf("未过期记录不应被删除: %+v err=%v", rec, err)
	}
	// 删除单条记录。
	if err := db.DeleteDeviceCode("device-1"); err != nil {
		t.Fatalf("delete device code: %v", err)
	}
	if rec, _ := db.GetDeviceCode("device-1"); rec != nil {
		t.Fatalf("删除后仍可查到记录: %+v", rec)
	}

	// 关闭后重新打开确认数据已持久化。
	if err := db.SaveDeviceCode(DeviceCode{DeviceCode: "device-3", UserCode: "QQQQQQQQ", Status: "pending", CreatedAt: now, ExpiresAt: now + 600}); err != nil {
		t.Fatalf("save persisted code: %v", err)
	}
	_ = db.Close()
	again, err := openSQLite(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer again.Close()
	if rec, err := again.GetDeviceCode("device-3"); err != nil || rec == nil {
		t.Fatalf("重开后记录缺失: %+v err=%v", rec, err)
	}
}
