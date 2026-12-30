// `tnt checks` 位置参数分类的测试。
//
// 来源：extensions/cli/src/commands/checksArgs.test.ts
package commands

import "testing"

func ptr(value string) *string { return &value }

func TestClassifyChecksArgument(t *testing.T) {
	url := "https://github.com/o/r/pull/7"

	t.Run("treats each implemented action as an action, list included", func(t *testing.T) {
		got := ClassifyChecksArgument(ptr("list"), nil)
		if got.Action != ChecksActionList || got.PrURL != nil {
			t.Errorf("list = %+v", got)
		}
		got = ClassifyChecksArgument(ptr("accept"), ptr(url))
		if got.Action != ChecksActionAccept || got.PrURL == nil || *got.PrURL != url {
			t.Errorf("accept = %+v", got)
		}
		got = ClassifyChecksArgument(ptr("reject"), nil)
		if got.Action != ChecksActionReject || got.PrURL != nil {
			t.Errorf("reject = %+v", got)
		}
	})

	t.Run("treats anything else in the first slot as the PR URL", func(t *testing.T) {
		got := ClassifyChecksArgument(ptr(url), nil)
		if got.Action != ChecksActionList || got.PrURL == nil || *got.PrURL != url {
			t.Errorf("url first = %+v", got)
		}
		got = ClassifyChecksArgument(nil, ptr(url))
		if got.Action != ChecksActionList || got.PrURL == nil || *got.PrURL != url {
			t.Errorf("url second = %+v", got)
		}
		got = ClassifyChecksArgument(nil, nil)
		if got.Action != ChecksActionList || got.PrURL != nil {
			t.Errorf("none = %+v", got)
		}
	})
}
