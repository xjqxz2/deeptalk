package requests

import "github.com/gin-gonic/gin"

// MCPServerRequest 是新建 / 修改 MCP 服务器的入参。
// 修改时字段可留空表示不改；新建时 name 与 url 必填。
type MCPServerRequest struct {
	Name      string            `json:"name" binding:"max=64"`      // 展示名
	URL       string            `json:"url" binding:"max=512"`      // 端点地址
	Transport string            `json:"transport" binding:"max=16"` // http / sse
	Headers   map[string]string `json:"headers"`                    // 自定义请求头
	Enabled   *bool             `json:"enabled"`                    // 开关；nil 表示不改
}

// Bind 绑定 JSON 请求体。
func (r *MCPServerRequest) Bind(c *gin.Context) error {
	return c.ShouldBindJSON(r)
}

// SkillUpdateRequest 是修改 Skill 的入参：改名或开关。
type SkillUpdateRequest struct {
	Name    *string `json:"name" binding:"omitempty,max=64"` // 新名称；nil 表示不改
	Enabled *bool   `json:"enabled"`                         // 开关；nil 表示不改
}

// Bind 绑定 JSON 请求体。
func (r *SkillUpdateRequest) Bind(c *gin.Context) error {
	return c.ShouldBindJSON(r)
}
