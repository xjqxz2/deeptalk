package b

import (
	"errors"
	"strings"

	"deeptalk/apis/requests"
	"deeptalk/apis/responses"
	"deeptalk/internal/speech"

	"github.com/gin-gonic/gin"
)

// SpeechStatsController 提供后台语音输入的时长统计（全局，按小时/天/月/年聚合）。
type SpeechStatsController struct {
	speech *speech.Service
}

// NewSpeechStatsController 创建语音统计控制器。
func NewSpeechStatsController(svc *speech.Service) *SpeechStatsController {
	return &SpeechStatsController{speech: svc}
}

// Stats 返回语音用量时间序列与窗口合计。
// granularity 支持 hour / day / month / year；留空默认 hour。
func (h *SpeechStatsController) Stats(c *gin.Context) {
	if h.speech == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "语音输入服务未启用")
		return
	}
	var req requests.SpeechStatsRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "统计参数不合法")
		return
	}
	granularity := strings.TrimSpace(req.Granularity)
	if granularity == "" {
		granularity = speech.GranularityHour
	}
	stats, err := h.speech.Stats(c.Request.Context(), granularity)
	if err != nil {
		if errors.Is(err, speech.ErrInvalidGranularity) {
			responses.Fail(c, responses.CodeInvalidArgument, "统计粒度只能是每时 / 每天 / 每月 / 每年")
			return
		}
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "语音统计加载失败，请稍后重试")
		return
	}
	responses.OK(c, responses.NewSpeechStatsResponse(stats))
}
