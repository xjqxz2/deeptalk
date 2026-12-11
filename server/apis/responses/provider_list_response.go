package responses

import "deeptalk/internal/provider"

// ProviderListResponse 是后台厂商列表的响应。
//
// 对应 GET /b/providers?filter=...，返回当前筛选下的厂商、全局计数与接入健康；
// 前端 ui/b/src/services/admin.ts 按 ProviderListData 读取。
type ProviderListResponse struct {
	// Items 是当前筛选下的厂商；没有数据时返回空数组而不是 null。
	Items []ProviderResponse `json:"items"`
	// Counts 是全局筛选计数（全部 / 预置 / 自定义 / 已启用），不随 filter 变化。
	Counts provider.Counts `json:"counts"`
	// Health 是接入健康摘要，与 GET /b/health 同源，厂商页顶部健康条用它。
	Health provider.Health `json:"health"`
}

// NewProviderListResponse 组装厂商列表响应。
//
// items 由控制器先用 NewProvider 映射好再传入：厂商状态胶囊需要调用厂商服务的
// Status 方法计算，响应层不持有业务服务，只负责拼装外壳。
func NewProviderListResponse(items []ProviderResponse, counts provider.Counts, health provider.Health) ProviderListResponse {
	if items == nil {
		items = make([]ProviderResponse, 0)
	}
	return ProviderListResponse{Items: items, Counts: counts, Health: health}
}
