// 工具层写入返回给模型的结果文本中的标记字符串；UI 侧按这些标记判断展示方式。
// 这些字符串面向模型，保持英文，只有由它们派生的标签才翻译。
// 来源：core/tools/resultMarkers.ts
package tools

const (
	MARKER_PERMISSION_DENIED = "Permission denied by user"
	MARKER_FILE_CREATED      = "Successfully created file"
	MARKER_FILE_EDITED       = "Successfully edited"
	MARKER_TASK_LIST         = "Task list"
)
