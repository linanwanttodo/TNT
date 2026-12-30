// MockRemoteServer 的存在性守卫。
//
// 来源：extensions/cli/test-utils/mockRemoteServer.test.ts
package test_utils

import "testing"

func TestMockRemoteServerDefined(t *testing.T) {
	t.Run("should be defined", func(t *testing.T) {
		if NewMockRemoteServer(MockRemoteServerConfig{}) == nil {
			t.Fatal("MockRemoteServer is nil")
		}
	})
}
