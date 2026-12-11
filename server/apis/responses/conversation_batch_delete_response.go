package responses

// ConversationBatchDeleteResponse 是批量删除会话的响应。
//
// 服务端只删除属于当前用户的会话：请求里哪些 id 不属于本人会被静默跳过，
// 所以 deleted 是「真正删掉的条数」，ids 是真正删掉的那些会话内部 ID，
// 前端按 ids 从侧栏移除，避免把越权失败误报成错误。
//
// JSON 键名 deleted / ids 与历史契约一致。
type ConversationBatchDeleteResponse struct {
	// Deleted 是真正删除的会话条数，等于 len(ids)。
	Deleted int `json:"deleted"`
	// IDs 是真正删除的会话内部 ID 列表；始终是数组（不是 null）。
	IDs []uint `json:"ids"`
}

// NewConversationBatchDeleteResponse 组装批量删除响应。
//
// 只传 ids 一个入参，deleted 由 len(ids) 推导：
// 两者分开传容易对不上，让结构体自己保证一致性。
func NewConversationBatchDeleteResponse(ids []uint) ConversationBatchDeleteResponse {
	if ids == nil {
		ids = []uint{}
	}
	return ConversationBatchDeleteResponse{Deleted: len(ids), IDs: ids}
}
