package responses

import "deeptalk/internal/chat"

// ConversationDetailResponse 是单个会话的包装响应。
//
// 新建会话与重命名会话共用：前端拿到服务端最终记录后
// 就地更新侧栏条目或跳转到新会话，不需要再拉一次列表。
//
// JSON 键名 conversation 与历史契约一致。
type ConversationDetailResponse struct {
	// Conversation 是会话元数据（id / public_id / 标题 / 模型 / 更新时间）。
	Conversation ConversationResponse `json:"conversation"`
}

// NewConversationDetailResponse 组装单个会话响应。
// 入参用指针：chat.Conversation 约 176 字节，属于 AGENTS.md 第 8 节的大结构体。
func NewConversationDetailResponse(conv *chat.Conversation) ConversationDetailResponse {
	return ConversationDetailResponse{Conversation: NewConversationDetail(conv)}
}
