package responses

import "deeptalk/internal/deepapps"

// AppListResponse 是右侧「应用面板」的列表响应。
//
// 应用容器（deepapps）是可选能力，管理器没启用或临时不可用时不返回错误码，
// 而是 200 + enabled=false + message：面板要能正常打开并提示原因，
// 而不是让用户看到一屏红色报错。
//
// JSON 键名 items / enabled / message 与历史契约一致；message 只在不可用时出现，
// 因此带 omitempty（可用时前端不需要这个键，旧契约里也没有）。
type AppListResponse struct {
	// Items 是应用摘要列表。
	// 始终是数组（不是 null）：前端拿到后直接遍历渲染，
	// 管理器不可用时返回空数组 + enabled=false，不需要再做判空。
	Items []deepapps.AppSummary `json:"items"`
	// Enabled 表示应用管理器是否可用；false 时前端隐藏「新建 / 打开」等操作。
	Enabled bool `json:"enabled"`
	// Message 是管理器不可用时给用户看的一句话原因（如「应用管理器未启用」）。
	// 可用时为空串并被省略，保持与旧响应「成功时没有 message 键」一致。
	Message string `json:"message,omitempty"`
}

// NewAppListResponse 组装应用列表响应。
//
// items 为 nil 时归一化成空数组：Go 的 nil slice 会被编码成 null，
// 前端 forEach 会直接抛错；错误分支原本就显式传 []deepapps.AppSummary{}，
// 这里统一成同一种形状。
func NewAppListResponse(items []deepapps.AppSummary, enabled bool, message string) AppListResponse {
	if items == nil {
		items = []deepapps.AppSummary{}
	}
	return AppListResponse{Items: items, Enabled: enabled, Message: message}
}
