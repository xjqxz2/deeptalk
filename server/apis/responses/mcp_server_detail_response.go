package responses

import "deeptalk/internal/personal"

// MCPServerDetailResponse 是单条 MCP 服务器的包装响应。
//
// 新建与修改都回这个结构：前端拿到服务端最终落库的记录（含 id、探测状态）
// 后就地替换列表项，不需要再拉一次列表。
//
// JSON 键名 server 与历史契约一致，前端从 data.server 取记录。
type MCPServerDetailResponse struct {
	// Server 是服务端保存后的 MCP 服务器记录；
	// 注意请求头只以 has_headers 布尔呈现，具体值（常含 API Key）不回传。
	Server MCPServerResponse `json:"server"`
}

// NewMCPServerDetailResponse 组装单条 MCP 服务器响应。
func NewMCPServerDetailResponse(item *personal.MCPServer) MCPServerDetailResponse {
	return MCPServerDetailResponse{Server: NewMCPServer(item)}
}
