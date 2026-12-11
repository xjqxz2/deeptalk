package responses

import "deeptalk/internal/chat"

// ConversationMessagesResponse 是「会话详情 + 全部消息」的响应。
//
// 进入会话时一次拿齐：会话元数据（标题、模型）与历史消息。
// 旧实现分两个字段放在一个 map 里，这里固化成命名结构，契约可审查。
//
// JSON 键名 conversation / messages 与历史契约一致。
type ConversationMessagesResponse struct {
	// Conversation 是会话元数据，前端用它渲染标题栏与模型标识。
	Conversation ConversationResponse `json:"conversation"`
	// Messages 是全部历史消息，按创建时间正序；
	// 始终是数组（不是 null），空会话显示空态。
	Messages []MessageResponse `json:"messages"`
}

// NewConversationMessagesResponse 组装会话与消息列表。
//
// messages 为 nil 时归一化成空数组（nil slice 会编码成 null）。
// 消息体较大（含正文、思考链、来源、附件），循环里逐项取指针避免复制。
func NewConversationMessagesResponse(conv *chat.Conversation, messages []chat.Message) ConversationMessagesResponse {
	out := make([]MessageResponse, 0, len(messages))
	for i := range messages {
		out = append(out, NewMessage(&messages[i]))
	}
	return ConversationMessagesResponse{
		Conversation: NewConversationDetail(conv),
		Messages:     out,
	}
}
