package c

import (
	"errors"
	"io"
	"net/http"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/speech"

	"github.com/gin-gonic/gin"
)

// SpeechController 提供语音输入：查询能力开关、上传录音并转写为文字。
//
// 录音在浏览器内转成 16 kHz 单声道 16 位 WAV 上传，服务端只校验并代调
// DeepSeek 语音识别（/v1/tools/asr），把转写文本返回给输入框。
type SpeechController struct {
	speech *speech.Service
}

// NewSpeechController 创建语音输入控制器。
func NewSpeechController(svc *speech.Service) *SpeechController {
	return &SpeechController{speech: svc}
}

// Config 返回当前是否启用语音输入。
// 始终返回 200：未配置 Key 时 enabled=false，前端隐藏麦克风入口，不弹报错。
func (h *SpeechController) Config(c *gin.Context) {
	enabled := h.speech != nil && h.speech.Enabled(c.Request.Context())
	responses.OK(c, responses.NewSpeechConfigResponse(enabled))
}

// Transcribe 接收 multipart 的 file 音频，转写为文字后返回。
// 录音大小由 MaxBytesReader 与 service 双重限制（DeepSeek：≤8 MiB、≤120 秒）。
func (h *SpeechController) Transcribe(c *gin.Context) {
	if h.speech == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "语音输入尚未开启，请联系管理员在后台配置 DeepSeek 语音 Key")
		return
	}
	// 多留 1MB 给 multipart 边界与表单头；真正的音频大小由 service 再校验。
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, speech.MaxAudioBytes+1<<20)
	file, err := c.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			responses.Fail(c, responses.CodeInvalidArgument, "录音文件过大，请控制在 2 分钟以内")
			return
		}
		responses.Fail(c, responses.CodeInvalidArgument, "没有收到录音文件，请重新录音")
		return
	}
	if file.Size > speech.MaxAudioBytes {
		responses.Fail(c, responses.CodeInvalidArgument, "录音文件过大，请控制在 2 分钟以内")
		return
	}
	opened, err := file.Open()
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "无法读取录音文件，请重新录音")
		return
	}
	defer opened.Close()
	audio, err := io.ReadAll(io.LimitReader(opened, speech.MaxAudioBytes+1))
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "读取录音文件失败，请重试")
		return
	}
	if len(audio) > speech.MaxAudioBytes {
		responses.Fail(c, responses.CodeInvalidArgument, "录音文件过大，请控制在 2 分钟以内")
		return
	}
	result, err := h.speech.Transcribe(c.Request.Context(), audio)
	if err != nil {
		h.failTranscribe(c, err)
		return
	}
	// 成功转写才记语音时长（上游计费口径）；记账失败只记日志，不能让用户拿不到文字。
	userID := uint(0)
	if current := middleware.CurrentUser(c); current != nil {
		userID = current.ID
	}
	if recordErr := h.speech.RecordUsage(c.Request.Context(), userID, result.DurationMS); recordErr != nil {
		_ = c.Error(recordErr)
	}
	responses.OK(c, responses.NewSpeechTranscribeResponse(result))
}

// failTranscribe 把语音识别的哨兵错误映射成统一错误码与用户可读的中文提示。
// 上游原始报错只写进 c.Error 日志链，不直接展示给用户。
func (h *SpeechController) failTranscribe(c *gin.Context, err error) {
	switch {
	case errors.Is(err, speech.ErrNotConfigured):
		responses.Fail(c, responses.CodeInvalidArgument, "语音输入尚未开启，请联系管理员在后台配置 DeepSeek 语音 Key")
	case errors.Is(err, speech.ErrUnsupportedFormat):
		responses.Fail(c, responses.CodeInvalidArgument, "录音格式无法识别，请重新录音")
	case errors.Is(err, speech.ErrTooLarge):
		responses.Fail(c, responses.CodeInvalidArgument, "录音文件过大，请控制在 2 分钟以内")
	case errors.Is(err, speech.ErrTooLong):
		responses.Fail(c, responses.CodeInvalidArgument, "录音过长，请控制在 2 分钟以内")
	case errors.Is(err, speech.ErrEmptyAudio):
		responses.Fail(c, responses.CodeInvalidArgument, "没有录到声音，请重试")
	case errors.Is(err, speech.ErrEmptyTranscript):
		responses.Fail(c, responses.CodeInvalidArgument, "没有识别到语音内容，请靠近麦克风再试一次")
	case errors.Is(err, speech.ErrRejected):
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "语音无法识别或未通过审核，请重新录音")
	case errors.Is(err, speech.ErrTimeout):
		_ = c.Error(err)
		responses.Fail(c, responses.CodeUpstream, "语音识别超时，请重试")
	case errors.Is(err, speech.ErrBusy):
		_ = c.Error(err)
		responses.Fail(c, responses.CodeUpstream, "语音识别服务繁忙，请稍后再试")
	case errors.Is(err, speech.ErrUpstream):
		_ = c.Error(err)
		responses.Fail(c, responses.CodeUpstream, "语音识别失败，请稍后再试")
	default:
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "语音识别失败，请稍后再试")
	}
}
