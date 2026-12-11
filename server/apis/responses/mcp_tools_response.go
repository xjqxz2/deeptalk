package responses

// MCPToolsResponse 是「立即探测 MCP 服务器」的响应。
//
// 探测会真正连一次用户的 MCP 端点并列出工具名，用于让用户确认配置是否可用；
// 只回工具名（已排序），不回工具描述与入参 schema——那是给模型看的，
// 用户只需要确认「连上了、有这几个工具」。
//
// JSON 键名 tools 与历史契约一致，前端从 data.tools 取字符串数组。
type MCPToolsResponse struct {
	// Tools 是探测到的工具名列表，按字母序排列；空数组表示连上了但没有工具。
	Tools []string `json:"tools"`
}

// NewMCPToolsResponse 组装探测结果。
//
// tools 为 nil 时归一化成空数组：nil slice 会被编码成 null，
// 前端对 null 做 .length / 遍历会出问题。
func NewMCPToolsResponse(tools []string) MCPToolsResponse {
	if tools == nil {
		tools = []string{}
	}
	return MCPToolsResponse{Tools: tools}
}
