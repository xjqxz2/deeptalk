package responses

import "deeptalk/internal/chat"

// ConversationListResponse 是会话列表响应（侧栏用）。
//
// 列表项只带列表页需要的字段（id / public_id / 标题 / 模型 / 更新时间 / 消息数），
// 正文与附件要进会话详情再拉，避免首屏响应过大。
//
// JSON 键名 items 与历史契约一致。
type ConversationListResponse struct {
	// Items 是会话列表，按最近更新时间倒序；始终是数组（不是 null）。
	Items []ConversationResponse `json:"items"`
}

// NewConversationListResponse 由领域模型批量组装列表响应。
//
// 入参用 slice 头部（24 字节），循环里逐项取指针，
// 不复制 chat.Summary 本体。
func NewConversationListResponse(items []chat.Summary) ConversationListResponse {
	out := make([]ConversationResponse, 0, len(items))
	for i := range items {
		out = append(out, NewConversation(&items[i]))
	}
	return ConversationListResponse{Items: out}
}
