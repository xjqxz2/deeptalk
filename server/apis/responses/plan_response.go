package responses

import (
	"time"

	"deeptalk/internal/billing"
)

// PlanResponse 是后台「套餐与限额」页的单个套餐响应。
//
// 字段与 ui/b/src/pages/plans/PlansPage.vue 里的 Plan 接口一一对应；
// 其中 sort_order / created_at / updated_at 前端暂未读取，但原来就在返回里，
// 属于既有契约的一部分，保留是为了「JSON 键名一个都不变」。
type PlanResponse struct {
	// ID 是套餐主键，前端用它定位 PUT /b/plans/:id 的目标。
	ID uint `json:"id"`
	// Code 是套餐编码，与 users.plan 落库的编码一致（free / pro / ultimate / unlimited）。
	Code string `json:"code"`
	// Name 是展示名，例如「免费版」「无限版」。
	Name string `json:"name"`
	// Description 是一句话说明，显示在套餐卡片上。
	Description string `json:"description"`
	// SpendLimitCents 是自然月费用上限，单位「分」；0 表示不限制。
	// 前端按 (cents/100).toFixed(2) 换算成元展示。
	SpendLimitCents int64 `json:"spend_limit_cents"`
	// LimitShort 是滚动 5 小时内允许的请求次数；0 表示不限制。
	LimitShort int `json:"limit_short"`
	// LimitWeek 是滚动 7 天内允许的请求次数；0 表示不限制。
	LimitWeek int `json:"limit_week"`
	// LimitMonth 是滚动 30 天内允许的请求次数；0 表示不限制。
	LimitMonth int `json:"limit_month"`
	// Enabled 表示套餐是否启用；停用只影响新开通，不影响已使用该套餐的用户。
	Enabled bool `json:"enabled"`
	// SortOrder 是后台列表排序值，数值越小越靠前。
	SortOrder int `json:"sort_order"`
	// CreatedAt 是创建时间。
	// 用指针 + omitempty：零值会序列化成 "0001-01-01T00:00:00Z"，
	// 前端会当成真实时间显示，比不显示更糟。
	CreatedAt *time.Time `json:"created_at,omitempty"`
	// UpdatedAt 是最后修改时间，零值处理规则同 CreatedAt。
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// NewPlanResponse 把套餐领域模型转成响应结构。
// 入参用指针：billing.Plan 约 152 字节，映射时只读不改，避免整结构体拷贝。
func NewPlanResponse(plan *billing.Plan) PlanResponse {
	if plan == nil {
		return PlanResponse{}
	}
	out := PlanResponse{
		ID:              plan.ID,
		Code:            plan.Code,
		Name:            plan.Name,
		Description:     plan.Description,
		SpendLimitCents: plan.SpendLimitCents,
		LimitShort:      plan.LimitShort,
		LimitWeek:       plan.LimitWeek,
		LimitMonth:      plan.LimitMonth,
		Enabled:         plan.Enabled,
		SortOrder:       plan.SortOrder,
	}
	// 只有非零时间才上报，避免零值被前端当成真实时间。
	if !plan.CreatedAt.IsZero() {
		created := plan.CreatedAt
		out.CreatedAt = &created
	}
	if !plan.UpdatedAt.IsZero() {
		updated := plan.UpdatedAt
		out.UpdatedAt = &updated
	}
	return out
}

// PlanListResponse 是 GET /b/plans 的响应：全部套餐（含已停用）。
//
// 外层键名 items 是既有契约，前端按 {items: Plan[]} 读取。
type PlanListResponse struct {
	// Items 是按 sort_order 升序排列的套餐；没有数据时返回空数组而不是 null，
	// 避免前端直接遍历时炸掉。
	Items []PlanResponse `json:"items"`
}

// NewPlanListResponse 批量转换套餐列表。
func NewPlanListResponse(items []billing.Plan) PlanListResponse {
	out := PlanListResponse{Items: make([]PlanResponse, 0, len(items))}
	for i := range items {
		out.Items = append(out.Items, NewPlanResponse(&items[i]))
	}
	return out
}

// PlanUpdateResponse 是 PUT /b/plans/:id 的响应：返回落库后的套餐。
//
// 外层键名 plan 是既有契约，前端按 {plan: Plan} 读取后
// 用 Object.assign 覆盖本地列表项，因此必须是完整字段而不是补丁。
type PlanUpdateResponse struct {
	// Plan 是更新后的完整套餐配置。
	Plan PlanResponse `json:"plan"`
}

// NewPlanUpdateResponse 组装单个套餐更新响应。
func NewPlanUpdateResponse(plan *billing.Plan) PlanUpdateResponse {
	return PlanUpdateResponse{Plan: NewPlanResponse(plan)}
}
