package responses

import (
	"time"

	"deeptalk/internal/personal"
)

// MCPServerResponse 是 MCP 服务器的响应体。
type MCPServerResponse struct {
	ID            uint       `json:"id"`              // 主键
	Name          string     `json:"name"`            // 展示名
	URL           string     `json:"url"`             // 端点
	Transport     string     `json:"transport"`       // http / sse
	Enabled       bool       `json:"enabled"`         // 开关
	ToolCount     int        `json:"tool_count"`      // 最近探测到的工具数
	LastError     string     `json:"last_error"`      // 最近一次连接错误
	LastCheckedAt *time.Time `json:"last_checked_at"` // 最近探测时间
	HasHeaders    bool       `json:"has_headers"`     // 是否配置了自定义请求头（不返回具体值，避免泄露令牌）
	CreatedAt     time.Time  `json:"created_at"`      // 创建时间
}

// NewMCPServer 构造 MCP 服务器响应；只读入参。
func NewMCPServer(item *personal.MCPServer) MCPServerResponse {
	if item == nil {
		return MCPServerResponse{}
	}
	return MCPServerResponse{
		ID:            item.ID,
		Name:          item.Name,
		URL:           item.URL,
		Transport:     item.Transport,
		Enabled:       item.Enabled,
		ToolCount:     item.ToolCount,
		LastError:     item.LastError,
		LastCheckedAt: item.LastCheckedAt,
		HasHeaders:    item.HeadersJSON != "",
		CreatedAt:     item.CreatedAt,
	}
}

// SkillResponse 是 Skill 的响应体；正文不回传，避免列表过大。
type SkillResponse struct {
	ID          uint      `json:"id"`          // 主键
	Name        string    `json:"name"`        // 名称
	Description string    `json:"description"` // 描述
	FileCount   int       `json:"file_count"`  // zip 内文件数
	SizeBytes   int64     `json:"size_bytes"`  // 原始 zip 大小
	Enabled     bool      `json:"enabled"`     // 开关
	CreatedAt   time.Time `json:"created_at"`  // 创建时间
}

// NewSkill 构造 Skill 响应。
func NewSkill(item *personal.Skill) SkillResponse {
	if item == nil {
		return SkillResponse{}
	}
	return SkillResponse{
		ID:          item.ID,
		Name:        item.Name,
		Description: item.Description,
		FileCount:   item.FileCount,
		SizeBytes:   item.SizeBytes,
		Enabled:     item.Enabled,
		CreatedAt:   item.CreatedAt,
	}
}

// QuotaResponse 是配额响应。
type QuotaResponse struct {
	MCPUsed    int64  `json:"mcp_used"`    // 已用 MCP 数
	MCPLimit   int    `json:"mcp_limit"`   // MCP 上限，-1 不限
	SkillUsed  int64  `json:"skill_used"`  // 已用 Skill 数
	SkillLimit int    `json:"skill_limit"` // Skill 上限，-1 不限
	Plan       string `json:"plan"`        // 当前套餐
}
