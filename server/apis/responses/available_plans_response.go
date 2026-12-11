package responses

import "deeptalk/internal/billing"

// AvailablePlansResponse 是 C 端可见的套餐列表响应。
//
// 登录页与用量卡片用它展示可选套餐；只返回启用的套餐，
// 数据源是 plans 表（套餐以表为唯一真相，不能硬编码）。
//
// 有意不叫 PlanListResponse：后台套餐管理（b 端）也用列表响应，
// 那个属于后台契约，与此处的「C 端可选项」分开命名，避免共享包重名。
//
// JSON 键名 items 与历史契约一致。
type AvailablePlansResponse struct {
	// Items 是启用的套餐列表；始终是数组（不是 null），
	// 计费服务未装配时返回空数组，前端隐藏套餐区块。
	Items []billing.Plan `json:"items"`
}

// NewAvailablePlansResponse 组装套餐列表响应。
//
// items 为 nil 时归一化成空数组：旧实现在未装配时传 []any{}（编码为 []），
// 统一成同一种形状，前端不需要区分 null 与 []。
func NewAvailablePlansResponse(items []billing.Plan) AvailablePlansResponse {
	if items == nil {
		items = []billing.Plan{}
	}
	return AvailablePlansResponse{Items: items}
}
