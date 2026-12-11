package responses

// MemoDeleteResponse 是删除灵感录的响应。
//
// 删除没有业务数据可回，旧实现回的是 gin.H{"deleted": true}：
// 前端只关心「是否删掉了」，所以这里固定 deleted=true（失败会走统一错误信封）。
//
// 有意不叫 DeletedResponse：b 端用户删除也用 {deleted:true}，那个通用形状
// 由后台侧定义（与本结构同形状是巧合，不是同一个契约）。
//
// JSON 键名 deleted 与历史契约一致。
type MemoDeleteResponse struct {
	// Deleted 恒为 true，表示这条灵感录已被删除。
	Deleted bool `json:"deleted"`
}

// NewMemoDeleteResponse 组装删除响应；只有成功路径会构造它，所以 Deleted 固定为 true。
func NewMemoDeleteResponse() MemoDeleteResponse {
	return MemoDeleteResponse{Deleted: true}
}
