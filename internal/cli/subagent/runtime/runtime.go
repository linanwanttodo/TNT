// 文件用途：Subagent Runtime 公共 API 入口（re-export 见对应 Go 包文件）：
// 创建、管理、与异步子代理会话通信的公开面。
//
// index.ts 只做 `export *` 再导出；Go 没有同名再导出语法，公开面就是本包
// 中的 spawner.go / resumer.go / ping_handler.go / injector.go /
// runtime_context.go。
//
// 来源：extensions/cli/src/subagent/runtime/index.ts
package runtime
