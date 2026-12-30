// 文件说明：测试 cron 表达式的解析与下一次触发时间计算。
package automations

import (
	"testing"
	"time"
)

// TestParseCronEvery 验证 @every 形式间隔表达式的解析及非法输入的报错。
func TestParseCronEvery(t *testing.T) {
	s, err := ParseCron("@every 15m")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, want := s.Next(base), base.Add(15*time.Minute); !got.Equal(want) {
		t.Fatalf("next = %v, want %v", got, want)
	}
	for _, bad := range []string{"@every", "@every nope", "@every 0s", "@every -5m"} {
		if _, err := ParseCron(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

// TestParseCronFiveField 覆盖五字段 cron 表达式在步长、区间、星期等场景下的下次触发时间。
func TestParseCronFiveField(t *testing.T) {
	// 测试用例表：包含表达式、基准时间以及期望的下一次触发时间。
	cases := []struct {
		expr string
		base time.Time
		want time.Time
	}{
		{
			expr: "*/5 * * * *",
			base: time.Date(2026, 1, 2, 3, 5, 30, 0, time.UTC),
			want: time.Date(2026, 1, 2, 3, 10, 0, 0, time.UTC),
		},
		{
			expr: "0 9 * * 1-5",
			base: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), // Friday
			want: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC),  // Monday
		},
		{
			expr: "30 2 1 * *",
			base: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			want: time.Date(2026, 2, 1, 2, 30, 0, 0, time.UTC),
		},
		{
			expr: "0 12 * * 0",
			base: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),  // Friday
			want: time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC), // Sunday
		},
		{
			expr: "0 12 * * 7",
			base: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			want: time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC),
		},
		{
			expr: "10,40 8-10/2 * 1,6 *",
			base: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			want: time.Date(2026, 1, 2, 8, 10, 0, 0, time.UTC),
		},
	}
	for _, tc := range cases {
		s, err := ParseCron(tc.expr)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.expr, err)
		}
		if got := s.Next(tc.base); !got.Equal(tc.want) {
			t.Fatalf("%q next = %v, want %v", tc.expr, got, tc.want)
		}
	}
}

// TestParseCronErrors 验证各种非法 cron 表达式都会返回错误。
func TestParseCronErrors(t *testing.T) {
	for _, bad := range []string{
		"",
		"* * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * * 13 *",
		"* * * * 8",
		"5-1 * * * *",
		"*/0 * * * *",
		"a * * * *",
		"1,,2 * * * *",
	} {
		if _, err := ParseCron(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
