// 测试服务容器的 waiter 泄漏测试：服务只结算一次，监听器不能残留在共享容器上。
//
// 来源：extensions/cli/src/services/testServiceContainer.test.ts
package services

import "testing"

// TS 用例通过 ../test-utils/testServiceContainer.js 的 createTestServiceContainer 驱动；
// 该 helper 的 Go 移植（internal/cli/test_utils，batch 18）尚未落盘，暂整体 skip。
// 恢复时逐条翻译三个用例：
//  1. attaches nothing that outlives a service coming up
//  2. attaches nothing that outlives a service failing
//  3. settles every name a multi-service wait asked for
func TestTestServiceContainerWaiters(t *testing.T) {
	t.Skip("依赖 extensions/cli/test-utils/testServiceContainer.ts 的 Go 移植（internal/cli/test_utils，batch 18），尚未落盘")
}
