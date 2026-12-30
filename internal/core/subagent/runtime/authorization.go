// 子 agent 会话控制授权：父会话可以控制自己的子会话，
// 同一子树的兄弟也可以互相读取/控制。
//
// 来源：core/subagent/runtime/authorization.ts
package runtime

// SubagentSessionIdentity 是会话在授权判断中需要的身份字段。
type SubagentSessionIdentity struct {
	ParentSessionID string
	SubagentType    string
}

// CanControlSubagentSession 判断 requester 是否可以控制 target 子会话。
func CanControlSubagentSession(
	target *SubagentSessionIdentity,
	parentSessionID string,
	requesterSessionID string,
	requester *SubagentSessionIdentity,
) bool {
	if target == nil || target.SubagentType == "" || target.ParentSessionID == "" {
		return false
	}
	if target.ParentSessionID == parentSessionID {
		return true
	}
	return requesterSessionID != "" &&
		requester != nil &&
		requester.SubagentType != "" &&
		requester.ParentSessionID == target.ParentSessionID
}
