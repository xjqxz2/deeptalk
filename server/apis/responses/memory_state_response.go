package responses

import "deeptalk/internal/memory"

// MemoryStateResponse 是「记忆开关状态」的轻量响应。
//
// 输入框上的灯泡按钮只需要两个布尔值，不该为此把整份记忆拉下来。
type MemoryStateResponse struct {
	// Enabled 是自动学习开关。
	Enabled bool `json:"enabled"`
	// Inject 是对话注入开关：灯泡按钮的亮灭就是它。
	Inject bool `json:"inject"`
}

// NewMemoryStateResponse 组装开关状态响应。
// profile 为 nil 时按「全关」返回：读不到状态时宁可显示未启用，
// 也不要编造一个「已开启」让用户以为记忆正在生效。
func NewMemoryStateResponse(profile *memory.Profile) MemoryStateResponse {
	if profile == nil {
		return MemoryStateResponse{}
	}
	return MemoryStateResponse{Enabled: profile.Enabled, Inject: profile.Inject}
}
