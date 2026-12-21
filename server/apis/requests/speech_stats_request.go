package requests

import "github.com/gin-gonic/gin"

// SpeechStatsRequest 是后台查询语音用量统计的请求参数。
type SpeechStatsRequest struct {
	// Granularity 是统计粒度：hour（最近 24 小时）/ day（最近 30 天）/
	// month（最近 12 个月）/ year（最近 5 年）；留空默认 hour，非法值由 Service 拒绝。
	Granularity string `form:"granularity"`
}

// Bind 解析查询参数；粒度合法性由 Service 校验并映射成统一错误码。
func (r *SpeechStatsRequest) Bind(c *gin.Context) error {
	return c.ShouldBindQuery(r)
}
