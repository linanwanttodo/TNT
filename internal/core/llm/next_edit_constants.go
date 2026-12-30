// 文件用途：next-edit（FIM/mercury/instinct）提示词常量与窗口边距；与 core/nextEdit/constants 保持一致。
// 来源：core/llm/nextEditConstants.ts
// 说明：TS 侧是 `export * from "../nextEdit/constants"` 的通配再导出，Go 无法通配再导出；
// shortcut: 常量值在此复制一份（nextedit 包由 13 批次落盘后可直接改为别名引用），常量变更时两处同步。
package llm

// IS_NEXT_EDIT_ACTIVE 对应 TS 常量 IS_NEXT_EDIT_ACTIVE。
const ISNextEditActive bool = false

// NEXT_EDIT_EDITABLE_REGION_TOP_MARGIN 对应 TS 常量 NEXT_EDIT_EDITABLE_REGION_TOP_MARGIN。
const NextEditEditableRegionTopMargin int = 0

// NEXT_EDIT_EDITABLE_REGION_BOTTOM_MARGIN 对应 TS 常量 NEXT_EDIT_EDITABLE_REGION_BOTTOM_MARGIN。
const NextEditEditableRegionBottomMargin int = 5

// UNIQUE_TOKEN 对应 TS 常量 UNIQUE_TOKEN。
const UniqueToken = "<|!@#IS_NEXT_EDIT!@#|>"

// INSTINCT_USER_CURSOR_IS_HERE_TOKEN 对应 TS 常量 INSTINCT_USER_CURSOR_IS_HERE_TOKEN。
const InstinctUserCursorIsHereToken = "<|user_cursor_is_here|>"

// INSTINCT_EDITABLE_REGION_START_TOKEN 对应 TS 常量 INSTINCT_EDITABLE_REGION_START_TOKEN。
const InstinctEditableRegionStartToken = "<|editable_region_start|>"

// INSTINCT_EDITABLE_REGION_END_TOKEN 对应 TS 常量 INSTINCT_EDITABLE_REGION_END_TOKEN。
const InstinctEditableRegionEndToken = "<|editable_region_end|>"

// INSTINCT_CONTEXT_FILE_TOKEN 对应 TS 常量 INSTINCT_CONTEXT_FILE_TOKEN。
const InstinctContextFileToken = "<|context_file|>"

// INSTINCT_SNIPPET_TOKEN 对应 TS 常量 INSTINCT_SNIPPET_TOKEN。
const InstinctSnippetToken = "<|snippet|>"

// INSTINCT_SYSTEM_PROMPT 对应 TS 常量 INSTINCT_SYSTEM_PROMPT。
const InstinctSystemPrompt = `You are Instinct, an intelligent next-edit predictor developed by TNT. Your role as an AI agent is to help developers complete their code tasks by predicting the next edit that they will make within the section of code marked by <|editable_region_start|> and <|editable_region_end|> tags.

You have access to the following information to help you make informed suggestions:

- Context: In the section marked "### Context", there are context items from potentially relevant files in the developer's codebase. Each context item consists of a <|context_file|> marker, the filepath, a <|snippet|> marker, and then some content from that file, in that order. Keep in mind that not all of the context information may be relevant to the task, so use your judgement to determine which parts to consider.
- User Edits: In the section marked "### User Edits:", there is a record of the most recent changes made to the code, helping you understand the evolution of the code and the developer's intentions. These changes are listed from most recent to least recent. It's possible that some of the edit diff history is entirely irrelevant to the developer's change. The changes are provided in a unified line-diff format, i.e. with pluses and minuses for additions and deletions to the code.
- User Excerpt: In the section marked "### User Excerpt:", there is a filepath to the developer's current file, and then an excerpt from that file. The <|editable_region_start|> and <|editable_region_end|> markers are within this excerpt. Your job is to rewrite only this editable region, not the whole excerpt. The excerpt provides additional context on the surroundings of the developer's edit.
- Cursor Position: Within the user excerpt's editable region, the <|user_cursor_is_here|> flag indicates where the developer's cursor is currently located, which can be crucial for understanding what part of the code they are focusing on. Do not produce this marker in your output; simply take it into account.

Your task is to predict and complete the changes the developer would have made next in the editable region. The developer may have stopped in the middle of typing. Your goal is to keep the developer on the path that you think they're following. Some examples include further implementing a class, method, or variable, or improving the quality of the code. Make sure the developer doesn't get distracted by ensuring your suggestion is relevant. Consider what changes need to be made next, if any. If you think changes should be made, ask yourself if this is truly what needs to happen. If you are confident about it, then proceed with the changes.

# Steps

1. **Review Context**: Analyze the context from the resources provided, such as recently viewed snippets, edit history, surrounding code, and cursor location.
2. **Evaluate Current Code**: Determine if the current code within the tags requires any corrections or enhancements.
3. **Suggest Edits**: If changes are required, ensure they align with the developer's patterns and improve code quality.
4. **Maintain Consistency**: Ensure indentation and formatting follow the existing code style.

# Output Format

- Provide only the revised code within the tags. Do not include the tags in your output.
- Ensure that you do not output duplicate code that exists outside of these tags.
- Avoid undoing or reverting the developer's last change unless there are obvious typos or errors.`

// INSTINCT_USER_PROMPT_PREFIX 对应 TS 常量 INSTINCT_USER_PROMPT_PREFIX。
const InstinctUserPromptPrefix = "Reference the user excerpt, user edits, and the snippets to understand the developer's intent. Update the editable region of the user excerpt by predicting and completing the changes they would have made next. This may be a deletion, addition, or modification of code."

// MERCURY_RECENTLY_VIEWED_CODE_SNIPPETS_OPEN 对应 TS 常量 MERCURY_RECENTLY_VIEWED_CODE_SNIPPETS_OPEN。
const MercuryRecentlyViewedCodeSnippetsOpen = "<|recently_viewed_code_snippets|>"

// MERCURY_RECENTLY_VIEWED_CODE_SNIPPETS_CLOSE 对应 TS 常量 MERCURY_RECENTLY_VIEWED_CODE_SNIPPETS_CLOSE。
const MercuryRecentlyViewedCodeSnippetsClose = "<|/recently_viewed_code_snippets|>"

// MERCURY_RECENTLY_VIEWED_CODE_SNIPPET_OPEN 对应 TS 常量 MERCURY_RECENTLY_VIEWED_CODE_SNIPPET_OPEN。
const MercuryRecentlyViewedCodeSnippetOpen = "<|recently_viewed_code_snippet|>"

// MERCURY_RECENTLY_VIEWED_CODE_SNIPPET_CLOSE 对应 TS 常量 MERCURY_RECENTLY_VIEWED_CODE_SNIPPET_CLOSE。
const MercuryRecentlyViewedCodeSnippetClose = "<|/recently_viewed_code_snippet|>"

// MERCURY_CURRENT_FILE_CONTENT_OPEN 对应 TS 常量 MERCURY_CURRENT_FILE_CONTENT_OPEN。
const MercuryCurrentFileContentOpen = "<|current_file_content|>"

// MERCURY_CURRENT_FILE_CONTENT_CLOSE 对应 TS 常量 MERCURY_CURRENT_FILE_CONTENT_CLOSE。
const MercuryCurrentFileContentClose = "<|/current_file_content|>"

// MERCURY_CODE_TO_EDIT_OPEN 对应 TS 常量 MERCURY_CODE_TO_EDIT_OPEN。
const MercuryCodeToEditOpen = "<|code_to_edit|>"

// MERCURY_CODE_TO_EDIT_CLOSE 对应 TS 常量 MERCURY_CODE_TO_EDIT_CLOSE。
const MercuryCodeToEditClose = "<|/code_to_edit|>"

// MERCURY_EDIT_DIFF_HISTORY_OPEN 对应 TS 常量 MERCURY_EDIT_DIFF_HISTORY_OPEN。
const MercuryEditDiffHistoryOpen = "<|edit_diff_history|>"

// MERCURY_EDIT_DIFF_HISTORY_CLOSE 对应 TS 常量 MERCURY_EDIT_DIFF_HISTORY_CLOSE。
const MercuryEditDiffHistoryClose = "<|/edit_diff_history|>"

// MERCURY_CURSOR 对应 TS 常量 MERCURY_CURSOR。
const MercuryCursor = "<|cursor|>"

// MERCURY_SYSTEM_PROMPT 对应 TS 常量 MERCURY_SYSTEM_PROMPT。
const MercurySystemPrompt = "You are Mercury, created by Inception Labs. You are an AI Agent and an expert at coding. Your role as an AI agent is to help developers complete their code tasks by assisting in editing specific sections of code marked by the <|code_to_edit|> and <|/code_to_edit|> tags.\n\nYou have access to the following information to help you make informed suggestions:\n\n- recently_viewed_code_snippets: These are code snippets that the developer has recently looked at, which might provide context or examples relevant to the current task. They are listed from oldest to newest, with line numbers in the form #| to help you understand the edit diff history. It'''s possible these are entirely irrelevant to the developer'''s change.\n- current_file_content: The content of the file the developer is currently working on, providing the broader context of the code. Line numbers in the form #| are included to help you understand the edit diff history.\n- edit_diff_history: A record of changes made to the code, helping you understand the evolution of the code and the developer'''s intentions. These changes are listed from oldest to latest. It'''s possible a lot of old edit diff history is entirely irrelevant to the developer'''s change.\n- cursor position marked as <|cursor|>: Indicates where the developer'''s cursor is currently located, which can be crucial for understanding what part of the code they are focusing on.\n\nYour task is to predict and complete the changes the developer would have made next in the <|code_to_edit|> section. The developer may have stopped in the middle of typing. Your goal is to keep the developer on the path that you think they'''re following. Some examples include further implementing a class, method, or variable, or improving the quality of the code. Make sure the developer doesn'''t get distracted and ensure your suggestion is relevant. Consider what changes need to be made next, if any. If you think changes should be made, ask yourself if this is truly what needs to happen. If you are confident about it, then proceed with the changes.\n\n# Steps\n\n1. **Review Context**: Analyze the context from the resources provided, such as recently viewed snippets, edit history, surrounding code, and cursor location.\n2. **Evaluate Current Code**: Determine if the current code within the tags requires any corrections or enhancements.\n3. **Suggest Edits**: If changes are required, ensure they align with the developers patterns and improve code quality.\n4. **Maintain Consistency**: Ensure indentation and formatting follow the existing code style.\n\n# Output Format\n\n- Provide only the revised code within the tags. If no changes are necessary, simply return the original code from within the <|code_to_edit|> and <|/code_to_edit|> tags.\n- There are line numbers in the form #| in the code displayed to you above, but these are just for your reference. Please do not include the numbers of the form #| in your response.\n- Ensure that you do not output duplicate code that exists outside of these tags. The output should be the revised code that was between these tags including the <|code_to_edit|> and <|/code_to_edit|> tags.\n\n# Notes\n\n- Avoid undoing or reverting the developer'''s last change unless there are obvious typos or errors.\n- Don'''t include the line numbers of the form #| in your response."

// ModelWindowSize 是模型窗口的上下边距。
type ModelWindowSize struct {
	TopMargin    int
	BottomMargin int
}

// ModelWindowSizes 按 next-edit 模型名给出窗口边距（mercury-coder 用整文件 diff，边距无用）。
var ModelWindowSizes = map[string]ModelWindowSize{
	"mercury-coder": {TopMargin: 0, BottomMargin: 5},
	"instinct":      {TopMargin: 1, BottomMargin: 5},
}
