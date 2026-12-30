// sessionNotices 的单元测试，逐条对应 TS 的 sessionNotices.test.ts。
//
// 来源：extensions/cli/src/ui/sessionNotices.test.ts
package ui

import "testing"

func TestSessionNoticesAnchorAndQuery(t *testing.T) {
	ClearSessionNotices()
	AppendSessionNotice("  /cost answer  ", 2)
	AppendSessionNotice("/status answer", 2)
	rows := GetSessionNotices()
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Text != "/cost answer" || rows[0].HistoryLength != 2 || rows[1].Text != "/status answer" || rows[1].HistoryLength != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	ClearSessionNotices()
}

func TestSessionNoticesGroupByAnchor(t *testing.T) {
	rows := []SessionNotice{
		{ID: 1, Text: "a", HistoryLength: 0},
		{ID: 2, Text: "b", HistoryLength: 2},
		{ID: 3, Text: "c", HistoryLength: 9},
	}
	grouped := NoticesByHistoryIndex(rows, 3)
	ids := func(list []SessionNotice) []int {
		out := make([]int, 0, len(list))
		for _, row := range list {
			out = append(out, row.ID)
		}
		return out
	}
	check := func(index int, want []int) {
		got := ids(grouped[index])
		if len(got) != len(want) {
			t.Fatalf("bucket %d = %v, want %v", index, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("bucket %d = %v, want %v", index, got, want)
			}
		}
	}
	check(0, []int{1})
	check(2, []int{2})
	check(3, []int{3})
}

func TestSessionNoticesCap(t *testing.T) {
	ClearSessionNotices()
	for i := 0; i < 24; i++ {
		AppendSessionNotice("row "+itoa(i), i)
	}
	rows := GetSessionNotices()
	if len(rows) != 20 {
		t.Fatalf("len = %d", len(rows))
	}
	if rows[0].Text != "row 4" {
		t.Fatalf("first = %q", rows[0].Text)
	}
	if rows[len(rows)-1].Text != "row 23" {
		t.Fatalf("last = %q", rows[len(rows)-1].Text)
	}
	ClearSessionNotices()
}

func TestSessionNoticesNotifyOnlyOnRealChange(t *testing.T) {
	ClearSessionNotices()
	calls := 0
	unsubscribe := SubscribeSessionNotices(func() { calls++ })

	AppendSessionNotice("answer", 0)
	AppendSessionNotice("   ", 0)
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	ClearSessionNotices()
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}

	ClearSessionNotices()
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 after no-op clear", calls)
	}

	unsubscribe()
	AppendSessionNotice("after unsubscribe", 0)
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 after unsubscribe", calls)
	}
	ClearSessionNotices()
}
