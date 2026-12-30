// 流式引擎的导入面：TS 侧这里只做重导出（权限流程、分片处理、用量遥测、工具执行与派发），
// Go 同包内这些函数直接可用，本文件用编译期引用固定住这个对外的符号清单。
//
// 来源：core/stream/streamChatResponse.helpers.ts
package stream

var _ = []any{
	CheckToolPermissionApproval,
	HandlePermissionDenied,
	RequestUserPermission,
	ProcessChunkContent,
	ProcessToolCallDelta,
	TrackFirstTokenTime,
	CacheTokensFrom,
	RecordRoundAccounting,
	RecordStreamTelemetry,
	ExecuteStreamedToolCalls,
	PreprocessStreamedToolCalls,
	DispatchApprovedCall,
	NoteToolUpdate,
}
