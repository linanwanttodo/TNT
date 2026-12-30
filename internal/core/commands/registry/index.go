// 斜杠命令注册表包：对应 TS 的 barrel（index.ts），在 Go 中同包符号直接可用，
// 此文件只保留包文档与导出清单说明。
//
// 来源：core/commands/registry/index.ts
package registry

// 本包导出（与 TS index.ts 一致）：
//   - BuiltinCommandDescriptors、RemoteCommandDescriptors（builtins.go）
//   - CreateCommandRegistry、FilterCommands、ParseSlashInput、
//     CommandConflict、CommandContribution、CommandRegistry、ParsedSlashInput（registry.go）
//   - CommandDescriptor、CommandKind、CommandResult、CommandSource、
//     CommandSubcommand、CommandSurface（types.go）
