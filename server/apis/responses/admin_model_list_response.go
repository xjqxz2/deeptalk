package responses

import "deeptalk/internal/provider"

// AdminModelListResponse 是后台模型路由表的响应。
//
// 对应 GET /b/models，返回全部模型与当前默认 / 兜底路由；
// 前端按 {items: AdminModel[], routing: Routing} 读取。
type AdminModelListResponse struct {
	// Items 是全部模型（含已停用）；没有数据时返回空数组而不是 null。
	Items []AdminModelResponse `json:"items"`
	// Routing 是平台当前默认模型与兜底模型的 ID，0 表示未设置。
	Routing provider.Routing `json:"routing"`
}

// NewAdminModelListResponse 批量转换模型列表并附带路由配置。
func NewAdminModelListResponse(items []provider.Model, routing provider.Routing) AdminModelListResponse {
	out := AdminModelListResponse{
		Items:   make([]AdminModelResponse, 0, len(items)),
		Routing: routing,
	}
	for i := range items {
		out.Items = append(out.Items, NewAdminModel(&items[i]))
	}
	return out
}
