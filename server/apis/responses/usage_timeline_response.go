package responses

import "deeptalk/internal/chat"

// DailyUsageResponse 是后台用量趋势里的单日数据点。
type DailyUsageResponse struct {
	// Date 是日期，格式 YYYY-MM-DD（服务器本地时区）。
	Date string `json:"date"`
	// Tokens 是当天消耗的 tokens 总数，包含输入与输出。
	Tokens int64 `json:"tokens"`
	// Messages 是当天助手回答条数，后台用它展示「消息量」。
	Messages int64 `json:"messages"`
}

// UsageTotalsResponse 是所选区间的用量合计。
type UsageTotalsResponse struct {
	// Tokens 是区间内 tokens 合计。
	Tokens int64 `json:"tokens"`
	// Messages 是区间内助手回答条数合计。
	Messages int64 `json:"messages"`
}

// UsageTimelineResponse 是后台「用量统计」页的响应。
//
// 对应前端 ui/shared/src/types.ts 的 UsageTimeline：{days, totals}。
// totals 在这里统一计算，控制器不再自己做聚合，避免各处各算一套口径。
type UsageTimelineResponse struct {
	// Days 是按日期升序排列的每日用量；没有数据时返回空数组而不是 null。
	Days []DailyUsageResponse `json:"days"`
	// Totals 是 Days 的合计，前端用它算日均与每日占比。
	Totals UsageTotalsResponse `json:"totals"`
}

// NewUsageTimelineResponse 把每日用量转成响应，并顺带算出区间合计。
func NewUsageTimelineResponse(days []chat.DailyUsage) UsageTimelineResponse {
	out := UsageTimelineResponse{Days: make([]DailyUsageResponse, 0, len(days))}
	for i := range days {
		item := days[i]
		out.Days = append(out.Days, DailyUsageResponse{
			Date:     item.Date,
			Tokens:   item.Tokens,
			Messages: item.Messages,
		})
		out.Totals.Tokens += item.Tokens
		out.Totals.Messages += item.Messages
	}
	return out
}
