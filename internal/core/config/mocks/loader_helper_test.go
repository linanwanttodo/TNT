// loader 的 vitest mock 等价物。
// 来源：core/config/__mocks__/loader.ts
package mocks

// LoadConfiguration 对应 loadConfiguration(options) 的 mock（默认返回 nil）。
var LoadConfiguration = NewRecorder(nil)
