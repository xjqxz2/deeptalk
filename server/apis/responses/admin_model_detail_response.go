package responses

import "deeptalk/internal/provider"

// AdminModelDetailResponse 是单个模型的响应外壳：新增、编辑、启停共用。
//
// 外层键名 model 是既有契约，前端按 {model: AdminModel} 读取后再刷新列表项。
type AdminModelDetailResponse struct {
	// Model 是落库后的完整模型配置。
	Model AdminModelResponse `json:"model"`
}

// NewAdminModelDetailResponse 组装单个模型响应。
// m 为 nil 时返回空外壳而不是 panic：响应层只做只读映射，不应因上游返回空值崩溃。
func NewAdminModelDetailResponse(m *provider.Model) AdminModelDetailResponse {
	if m == nil {
		return AdminModelDetailResponse{}
	}
	return AdminModelDetailResponse{Model: NewAdminModel(m)}
}
