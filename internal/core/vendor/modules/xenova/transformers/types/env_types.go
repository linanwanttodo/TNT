// 文件用途：@xenova/transformers 的 env.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/env.d.ts
package types

// 导出命名空间（TS）：export namespace env { export namespace backends { export { onnx_env as onnx }; export let tfjs: {}; } export { __dirname }; export { VERSION as version }; export let allowRemoteModels: boolean; export let remoteHost: string; export let remotePathTemplate: string; export let allowLocalModels: boolean; export { localModelPath }; export { FS_AVAILABLE as useFS }; export { WEB_CACHE_AVAILABLE as useB

// 重新导出（TS）：export {};
