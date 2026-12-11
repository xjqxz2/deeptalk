package requests

import "github.com/gin-gonic/gin"

// UpdateMemorySettingsRequest 是「记忆开关」的 JSON 请求体。
//
// 两个字段都用指针：它俩是**互相独立**的开关（自动学习 / 对话注入），
// 调用方可能只想改其中一个。用 bool 值类型会把「没传」当成 false，
// 静默把另一个关掉。
type UpdateMemorySettingsRequest struct {
	// Enabled 控制自动学习：是否继续从新对话里提炼记忆。
	// nil 表示本次不改。
	Enabled *bool `json:"enabled"`

	// Inject 控制对话注入：回答时是否带上已有记忆。
	// nil 表示本次不改。
	Inject *bool `json:"inject"`
}

// Bind 解析并校验 JSON 请求体。
func (r *UpdateMemorySettingsRequest) Bind(c *gin.Context) error {
	return c.ShouldBindJSON(r)
}
