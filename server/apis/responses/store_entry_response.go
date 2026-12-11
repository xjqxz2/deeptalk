package responses

// StoreEntryResponse 是「用户私有存储」单条记录的详情响应。
//
// 与列表不同，这里**会返回明文值**：用户有权查看自己的数据，
// 前端默认遮住、点「显示」才展开；服务端脱敏反而让人无法核对内容。
// 之所以按需返回而不是在列表里全给，是为了避免一次把全部凭据倒进浏览器。
//
// JSON 键名 key / value / note 与历史契约一致。
type StoreEntryResponse struct {
	// Key 是条目键名（形如 mcp.github.cookie / token.jira）。
	Key string `json:"key"`
	// Value 是解密后的明文值；可能是 Cookie 或 API Key，前端默认遮罩。
	Value string `json:"value"`
	// Note 是用户或模型写的备注，便于识别用途；可能为空串。
	Note string `json:"note"`
}

// NewStoreEntryResponse 组装单条存储详情响应。
// 三个字段都原样透传，不做裁剪：用户核对内容时需要看到完整值。
func NewStoreEntryResponse(key, value, note string) StoreEntryResponse {
	return StoreEntryResponse{Key: key, Value: value, Note: note}
}
