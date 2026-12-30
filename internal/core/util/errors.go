// 错误工具：沿 cause 链查找根因，以及 TntError 错误类型与原因枚举。
//
// 来源：core/util/errors.ts
package util

// GetRootCause 沿 cause 链返回最底层错误；没有 cause 时返回原错误。
func GetRootCause(err error) error {
	for err != nil {
		// 同时支持 Go 的 Unwrap 链与 TntError 的 Cause 字段。
		if tntErr, ok := err.(*TntError); ok && tntErr.Cause != nil {
			err = tntErr.Cause
			continue
		}
		if unwrapper, ok := err.(interface{ Unwrap() error }); ok {
			next := unwrapper.Unwrap()
			if next != nil {
				err = next
				continue
			}
		}
		return err
	}
	return nil
}

// TntError 是带原因码的业务错误（对应 TS 的 TntError 类）。
type TntError struct {
	Reason  TntErrorReason
	Message string
	Cause   error
}

// NewTntError 创建 TntError。
func NewTntError(reason TntErrorReason, message string) *TntError {
	return &TntError{Reason: reason, Message: message}
}

func (e *TntError) Error() string { return e.Message }

// Name 返回错误名，与 TS 的 error.name 一致。
func (e *TntError) Name() string { return "TntError" }

func (e *TntError) Unwrap() error { return e.Cause }

// TntErrorReason 是 TntError 的原因码枚举。
type TntErrorReason string

const (
	// Find and Replace validation errors
	TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings TntErrorReason = "find_and_replace_identical_old_and_new_strings"
	TntErrorReasonFindAndReplaceMissingOldString          TntErrorReason = "find_and_replace_missing_old_string"
	TntErrorReasonFindAndReplaceNonFirstEmptyOldString    TntErrorReason = "find_and_replace_non_first_empty_old_string"
	TntErrorReasonFindAndReplaceMissingNewString          TntErrorReason = "find_and_replace_missing_new_string"
	TntErrorReasonFindAndReplaceInvalidReplaceAll         TntErrorReason = "find_and_replace_invalid_replace_all"
	TntErrorReasonFindAndReplaceOldStringNotFound         TntErrorReason = "find_and_replace_old_string_not_found"
	TntErrorReasonFindAndReplaceMultipleOccurrences       TntErrorReason = "find_and_replace_multiple_occurrences"
	TntErrorReasonFindAndReplaceMissingFilepath           TntErrorReason = "find_and_replace_missing_filepath"

	// Multi-edit
	TntErrorReasonMultiEditEditsArrayRequired        TntErrorReason = "multi_edit_edits_array_required"
	TntErrorReasonMultiEditEditsArrayEmpty           TntErrorReason = "multi_edit_edits_array_empty"
	TntErrorReasonMultiEditSubsequentEditsOnCreation TntErrorReason = "multi_edit_subsequent_edits_on_creation"
	TntErrorReasonMultiEditEmptyOldStringNotFirst    TntErrorReason = "multi_edit_empty_old_string_not_first"

	// General Edit
	TntErrorReasonEditToolFileNotRead TntErrorReason = "edit_tool_file_not_yet_read"

	// General File
	TntErrorReasonFileAlreadyExists       TntErrorReason = "file_already_exists"
	TntErrorReasonFileNotFound            TntErrorReason = "file_not_found"
	TntErrorReasonFileWriteError          TntErrorReason = "file_write_error"
	TntErrorReasonFileIsSecurityConcern   TntErrorReason = "file_is_security_concern"
	TntErrorReasonParentDirectoryNotFound TntErrorReason = "parent_directory_not_found"
	TntErrorReasonFileTooLarge            TntErrorReason = "file_too_large"
	TntErrorReasonPathResolutionFailed    TntErrorReason = "path_resolution_failed"
	TntErrorReasonInvalidLineNumber       TntErrorReason = "invalid_line_number"
	TntErrorReasonDirectoryNotFound       TntErrorReason = "directory_not_found"

	// Terminal/Command execution
	TntErrorReasonCommandExecutionFailed      TntErrorReason = "command_execution_failed"
	TntErrorReasonCommandNotAvailableInRemote TntErrorReason = "command_not_available_in_remote"

	// Search
	TntErrorReasonSearchExecutionFailed TntErrorReason = "search_execution_failed"

	// Rules
	TntErrorReasonRuleNotFound TntErrorReason = "rule_not_found"

	// Skills
	TntErrorReasonSkillNotFound TntErrorReason = "skill_not_found"

	// Tool calls
	TntErrorReasonToolNotFound    TntErrorReason = "tool_not_found"
	TntErrorReasonInvalidToolArgs TntErrorReason = "invalid_tool_args"

	// Other
	TntErrorReasonUnspecified TntErrorReason = "unspecified"
	TntErrorReasonUnknown     TntErrorReason = "unknown"
)
