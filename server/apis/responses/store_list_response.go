package responses

import "deeptalk/internal/store"

// StoreListResponse 是「用户私有存储」的列表响应。
//
// 只返回键名、大小、备注与用量，不返回明文值：
// 这里存的都是 Cookie / Token / API Key，一次把全部明文倒出来既危险也没必要，
// 用户要看某一条时再单独调详情接口。
//
// JSON 键名 items / usage 与历史契约一致。
type StoreListResponse struct {
	// Items 是存储条目（键名、明文字节数、备注、更新时间字符串）。
	// 始终是数组（不是 null），空列表前端显示「还没有数据」。
	Items []store.Info `json:"items"`
	// Usage 是当前用量（used 已用字节 / quota 总配额 1MB），用于画用量条。
	Usage store.Usage `json:"usage"`
}

// NewStoreListResponse 组装存储列表响应。
//
// items 为 nil 时归一化成空数组：nil slice 会编码成 null，前端遍历会报错。
func NewStoreListResponse(items []store.Info, usage store.Usage) StoreListResponse {
	if items == nil {
		items = []store.Info{}
	}
	return StoreListResponse{Items: items, Usage: usage}
}
