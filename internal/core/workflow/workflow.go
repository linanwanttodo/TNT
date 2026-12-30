// Package workflow 实现动态 workflow 运行时（core）：沙箱化编排脚本经宿主
// 提供的端口派发子代理。宿主（先是 CLI，后是 GUI）提供 dispatch / confirm /
// ledger 并渲染事件时间线。
//
// 给宿主的提醒：workflow 派发出去的子代理工具集里不能有 Workflow 工具——
// 不支持嵌套 workflow。
//
// 本文件对应 core/workflow/index.ts 的桶导出：Go 不需要再导出名字，各导出
// 符号就在本包的 runtime.go / sandbox.go / saved.go / ledger.go / schema.go /
// types.go / runs.go / plan.go / team_script.go 里。
//
// 来源：core/workflow/index.ts
package workflow
