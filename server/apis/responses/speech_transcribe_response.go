package responses

import "deeptalk/internal/speech"

// SpeechTranscribeResponse 是一次语音输入的转写结果。
//
// JSON 键名 text / duration_ms 与上游 DeepSeek ASR 响应保持同名，
// 前端只读取 text 插入输入框；duration_ms 供页面展示录音时长与排查。
type SpeechTranscribeResponse struct {
	// Text 是转写出的文字（已去除首尾空白），前端直接插入输入框。
	Text string `json:"text"`
	// DurationMS 是音频时长（毫秒）；上游未返回时由本地 WAV 头计算。
	DurationMS int `json:"duration_ms"`
}

// NewSpeechTranscribeResponse 组装语音转写响应。
func NewSpeechTranscribeResponse(result speech.Result) SpeechTranscribeResponse {
	return SpeechTranscribeResponse{Text: result.Text, DurationMS: result.DurationMS}
}
