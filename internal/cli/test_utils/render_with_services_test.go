// renderWithServices 通过真实组件测试间接覆盖，这里做最小冒烟。
//
// 来源：extensions/cli/test-utils/renderWithServices.test.tsx
package test_utils

import "testing"

func TestRenderWithServices(t *testing.T) {
	t.Run("is tested through actual usage in component tests", func(t *testing.T) {
		// This utility is tested through its usage in real component tests
		// rather than in isolation due to module mocking complexities
		rendered := RenderWithServices(nil, &RenderWithServicesOptions{
			Services: map[string]any{"config": "c"},
		})
		if rendered == nil || rendered.Container == nil {
			t.Fatal("RenderWithServices returned no container")
		}
		if _, ok := rendered.LastFrame(); ok {
			t.Fatal("fresh render should have no frame")
		}
	})
}
