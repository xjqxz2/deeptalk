package responses

// SpeechConfigResponse 是 C 端语音输入能力开关。
//
// 语音输入依赖后台配置的 DeepSeek 语音 Key（服务端加密存库）；未配置时
// enabled=false 且接口仍返回 200，前端据此隐藏麦克风入口，不弹错误。
// JSON 键名 enabled 与前端契约一致。
type SpeechConfigResponse struct {
	// Enabled 表示服务端是否已配置语音识别 Key、可以接受录音上传。
	Enabled bool `json:"enabled"`
}

// NewSpeechConfigResponse 组装语音输入配置响应。
func NewSpeechConfigResponse(enabled bool) SpeechConfigResponse {
	return SpeechConfigResponse{Enabled: enabled}
}
