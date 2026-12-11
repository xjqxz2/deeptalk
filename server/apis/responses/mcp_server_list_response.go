package responses

import "deeptalk/internal/personal"

// MCPServerListResponse 是「我的 MCP 服务器」列表响应。
//
// 只返回当前登录用户自己的记录：user_id 在 MCPServerResponse 里本来就不外发，
// 越权由 Service 层按 user_id 过滤保证。
//
// JSON 键名 items 与历史契约一致，前端从 data.items 取数组。
type MCPServerListResponse struct {
	// Items 是 MCP 服务器列表。
	// 始终是数组（不是 null）：前端直接遍历渲染，空列表显示「还没有添加」。
	Items []MCPServerResponse `json:"items"`
}

// NewMCPServerListResponse 由领域模型批量组装列表响应。
//
// 入参用 slice 的头部（24 字节），循环里再逐项取指针，
// 不会复制 personal.MCPServer 本体，符合「大结构体传指针」的约定。
func NewMCPServerListResponse(items []personal.MCPServer) MCPServerListResponse {
	out := make([]MCPServerResponse, 0, len(items))
	for i := range items {
		out = append(out, NewMCPServer(&items[i]))
	}
	return MCPServerListResponse{Items: out}
}
