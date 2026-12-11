package responses

import "deeptalk/internal/chat"

// MessageListResponse 是「增量拉取消息」的响应。
//
// 会话页每 20 秒带 after_id 轮询一次，只返回比 after_id 更新的消息，
// 用于「定时任务跑完后对话里自动出现新消息」而不必刷新整页。
// 因此响应只含 messages 一个键，与会话详情区分开。
//
// JSON 键名 messages 与历史契约一致。
type MessageListResponse struct {
	// Messages 是新增消息，按创建时间正序；没有新消息时是空数组（不是 null）。
	Messages []MessageResponse `json:"messages"`
}

// NewMessageListResponse 由领域模型批量组装消息响应。
// 入参用 slice 头部，循环里逐项取指针，不复制 chat.Message（约 248 字节）。
func NewMessageListResponse(messages []chat.Message) MessageListResponse {
	out := make([]MessageResponse, 0, len(messages))
	for i := range messages {
		out = append(out, NewMessage(&messages[i]))
	}
	return MessageListResponse{Messages: out}
}
