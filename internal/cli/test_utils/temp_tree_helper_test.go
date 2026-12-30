// 在预算时间内删除测试创建的目录，超时就报告失败而不是让套件挂死。
//
// Remove a directory the run created, with the retry budget on the whole attempt
// rather than on each path inside it.
//
// `rmSync`'s own `maxRetries` is applied to every entry it visits: forty tries at
// 250ms is ten seconds *per file*, so a directory of twenty-seven grammar copies
// cost one suite 200 seconds and it lost its hook timeout, while the lane sharing
// the runner timed out a render poll it had passed the run before.
//
// A temporary directory the operating system still refuses is worth reporting and
// not worth failing a suite over. Windows holds the directory a child process was
// started in until it has let go of every handle on that process, and nothing the
// caller does after the child exits speeds that up; the assertions that own the
// behaviour have already run by the time cleanup starts, and the next run gets a
// fresh directory either way.
//
// 来源：extensions/cli/test-utils/tempTree.ts
package test_utils

import (
	"os"
	"time"
)

// RemoveTreeWithinBudget 删除 dir，总预算 budgetMs 毫秒；返回 nil 表示删干净。
func RemoveTreeWithinBudget(dir string, budgetMs int) error {
	if budgetMs <= 0 {
		budgetMs = 6000
	}
	deadline := time.Now().Add(time.Duration(budgetMs) * time.Millisecond)
	var failure error
	for {
		if err := os.RemoveAll(dir); err == nil {
			return nil
		} else {
			failure = err
		}
		if !time.Now().Before(deadline) {
			return failure
		}
		// 与 TS 一样每 250ms 重试一次；不直接 sleep 超过上限，预算由调用方决定。
		time.Sleep(250 * time.Millisecond)
	}
}
