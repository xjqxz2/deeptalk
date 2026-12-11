package responses

import "deeptalk/internal/provider"

// ProviderDetailResponse 是单个厂商的响应外壳：新增、编辑、启停共用。
//
// 外层键名 provider 是既有契约，前端按 {provider: ProviderInfo} 读取；
// 内层用 ProviderResponse，保证编辑前后拿到的字段完全一致。
type ProviderDetailResponse struct {
	// Provider 是落库后的完整厂商，包含它的全部模型列表。
	Provider ProviderResponse `json:"provider"`
}

// NewProviderDetailResponse 组装单个厂商响应。
//
// status 是状态胶囊文案（已启用 / 待验证 / 连接失败 / 已停用），
// 由厂商服务计算后传入，响应层不做业务判断。
// p 为 nil 时返回空外壳而不是 panic：响应层是只读映射，不应因上游返回空值崩溃。
func NewProviderDetailResponse(p *provider.Provider, status string) ProviderDetailResponse {
	if p == nil {
		return ProviderDetailResponse{}
	}
	return ProviderDetailResponse{Provider: NewProvider(p, status)}
}
