// 文件用途：@xenova/transformers 的 backends/onnx.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/backends/onnx.d.ts
package backends

// ONNX 对应 TS 的导出let ONNX: typeof ONNX_WEB。
var ONNX any

// executionProviders 对应 TS 的导出const executionProviders: string[]。
var ExecutionProviders []string
