package responses

import "deeptalk/internal/provider"

// AvailableModelsResponse 是 C 端可选模型列表响应。
//
// 只返回启用中的模型；pinned_model_id 是管理员为当前用户指定的模型，
// 前端据此锁住模型选择器：指定后用户选别的也不生效，
// 与其让人「选了没反应」，不如直接把当前模型显示出来并置灰。
//
// 有意不叫 ModelListResponse：后台模型路由表（b 端）也用列表响应，
// 那个字段更多（价格、并发、默认/兜底），属于后台契约，分开命名避免重名。
//
// JSON 键名 items / pinned_model_id 与历史契约一致。
type AvailableModelsResponse struct {
	// Items 是可选模型列表；始终是数组（不是 null）。
	Items []ModelResponse `json:"items"`
	// PinnedModelID 是管理员指定的模型主键；0 表示不指定、跟随用户自选与平台默认。
	PinnedModelID uint `json:"pinned_model_id"`
}

// NewAvailableModelsResponse 由领域模型批量组装模型列表。
//
// pinnedModelID 直接透传，不做「0 是否省略」的处理：
// 前端的 TS 定义是 pinned_model_id?: number，但旧实现始终带这个键，
// 保留键名与出现时机不变，避免契约漂移。
func NewAvailableModelsResponse(items []provider.Model, pinnedModelID uint) AvailableModelsResponse {
	out := make([]ModelResponse, 0, len(items))
	for i := range items {
		out = append(out, NewModel(&items[i]))
	}
	return AvailableModelsResponse{Items: out, PinnedModelID: pinnedModelID}
}
