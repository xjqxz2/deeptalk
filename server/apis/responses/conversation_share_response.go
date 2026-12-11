package responses

import "deeptalk/internal/chat"

// ConversationShareResponse 是会话分享状态响应。
//
// 两个入口共用：GET 取当前分享、POST 创建（或复用）分享。
// 没有分享时 share 是 null（不是空对象）——前端据此判断「未分享」，
// 所以 Share 用指针 + 不带 omitempty：必须始终出现 share 键。
//
// JSON 键名 share 与历史契约一致。
type ConversationShareResponse struct {
	// Share 是当前分享链接；nil 表示这个会话还没有分享（前端显示「创建分享」）。
	Share *ShareResponse `json:"share"`
}

// NewConversationShareResponse 组装分享状态响应。
//
// share 为 nil 时返回 Share=nil，编码结果是 {"share":null}，
// 与旧实现 gin.H{"share": nil} 完全一致。
func NewConversationShareResponse(share *chat.Share) ConversationShareResponse {
	if share == nil {
		return ConversationShareResponse{}
	}
	// 先取地址再放进响应：ShareResponse 很小，但指针能表达「可能没有分享」的语义
	item := NewShare(share)
	return ConversationShareResponse{Share: &item}
}
