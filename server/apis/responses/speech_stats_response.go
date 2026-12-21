package responses

import "deeptalk/internal/speech"

// SpeechUsageBucketResponse 是语音用量统计里的一个时间桶。
//
// JSON 键名 key / label / count / duration_ms / billable_seconds 与前端
// ui/shared/src/types.ts 的 SpeechUsageBucket 一致，不要改名。
type SpeechUsageBucketResponse struct {
	// Key 是桶标识（完整时间）：小时 YYYY-MM-DD HH:00、天 YYYY-MM-DD、月 YYYY-MM、年 YYYY。
	Key string `json:"key"`
	// Label 是图表横轴短标签：HH:00、MM-DD、YYYY-MM、YYYY。
	Label string `json:"label"`
	// Count 是该时间桶内成功转写的次数。
	Count int64 `json:"count"`
	// DurationMS 是该时间桶内音频实际时长合计（毫秒）。
	DurationMS int64 `json:"duration_ms"`
	// BillableSeconds 是该时间桶内计费秒数合计（逐条向上取整到秒后求和）。
	BillableSeconds int64 `json:"billable_seconds"`
}

// SpeechUsageTotalsResponse 是所选统计窗口内的语音用量合计。
type SpeechUsageTotalsResponse struct {
	// Count 是窗口内成功转写次数合计。
	Count int64 `json:"count"`
	// DurationMS 是窗口内音频实际时长合计（毫秒）。
	DurationMS int64 `json:"duration_ms"`
	// BillableSeconds 是窗口内计费秒数合计（向上取整到秒后求和）。
	BillableSeconds int64 `json:"billable_seconds"`
}

// SpeechStatsResponse 是后台「语音统计」页的响应。
//
// Granularity 与请求一致；Buckets 按时间升序、无数据的桶已补零；
// Totals 由 Backend 统一计算，前端不要重复按桶加总（避免口径不一致）。
type SpeechStatsResponse struct {
	// Granularity 是本次统计粒度：hour / day / month / year。
	Granularity string `json:"granularity"`
	// Buckets 是补零后的时间序列；没有数据时也返回完整窗口的 0 值桶，图表直接渲染。
	Buckets []SpeechUsageBucketResponse `json:"buckets"`
	// Totals 是窗口内合计。
	Totals SpeechUsageTotalsResponse `json:"totals"`
}

// NewSpeechStatsResponse 把语音用量统计转换成后台响应。
func NewSpeechStatsResponse(stats speech.UsageStats) SpeechStatsResponse {
	out := SpeechStatsResponse{
		Granularity: stats.Granularity,
		Buckets:     make([]SpeechUsageBucketResponse, 0, len(stats.Buckets)),
	}
	for i := range stats.Buckets {
		item := stats.Buckets[i]
		out.Buckets = append(out.Buckets, SpeechUsageBucketResponse{
			Key:             item.Key,
			Label:           item.Label,
			Count:           item.Count,
			DurationMS:      item.DurationMS,
			BillableSeconds: item.BillableSeconds,
		})
	}
	out.Totals = SpeechUsageTotalsResponse{
		Count:           stats.Totals.Count,
		DurationMS:      stats.Totals.DurationMS,
		BillableSeconds: stats.Totals.BillableSeconds,
	}
	return out
}
