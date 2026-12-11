package responses

import "deeptalk/internal/memo"

// MemoDetailResponse 是单条灵感录的包装响应。
//
// 接口契约是 {"memo": {...}} 而不是直接摊平 MemoResponse：
// 外层留一个 memo 键，后续要加同级的附加信息（例如保存后的提示）时不用改形状。
// JSON 键名 memo 与历史契约一致，前端从 data.memo 取条目。
type MemoDetailResponse struct {
	// Memo 是保存后的灵感录条目（含服务端生成的主键与时间戳）。
	Memo MemoResponse `json:"memo"`
}

// NewMemoDetailResponse 组装单条灵感录响应。
//
// 入参用指针：memo.Memo 约 120 字节，属于 AGENTS.md 第 8 节点名的「大结构体」，
// 且控制器里传的就是 *memo.Memo，避免多一次拷贝。
func NewMemoDetailResponse(item *memo.Memo) MemoDetailResponse {
	return MemoDetailResponse{Memo: NewMemo(item)}
}
