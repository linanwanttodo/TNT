// 中继帧协议：手机端 ↔ 服务端 ↔ 宿主端之间透传的 JSON 信封。
package relay

import "encoding/json"

// 帧类型。
const (
	TypeMessage      = "message"       // 手机 → 宿主：用户输入
	TypeUserMessage  = "user_message"  // 宿主 → 手机：进入会话的用户输入
	TypeEvent        = "event"         // 宿主 → 手机：会话 AgentEvent
	TypeState        = "state"         // 宿主 → 手机：会话快照
	TypeStateRequest = "state_request" // 手机 → 宿主：请求当前快照
	TypePresence     = "presence"      // 服务端 → 两端：在线状态
)

// Frame 是中继上的一条消息信封。
type Frame struct {
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload,omitempty"`
}

// Encode 把帧编码成 JSON。
func (f Frame) Encode() ([]byte, error) { return json.Marshal(f) }

// DecodeFrame 解析一条中继帧。
func DecodeFrame(data []byte) (Frame, error) {
	var frame Frame
	if err := json.Unmarshal(data, &frame); err != nil {
		return Frame{}, err
	}
	return frame, nil
}

// String 从 payload 取字符串字段。
func (f Frame) String(key string) string {
	value, _ := f.Payload[key].(string)
	return value
}

// Bool 从 payload 取布尔字段。
func (f Frame) Bool(key string) (bool, bool) {
	value, ok := f.Payload[key].(bool)
	return value, ok
}
