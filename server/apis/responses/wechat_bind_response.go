package responses

// WeChatBindResponse 是「绑定微信 openid」的响应。
//
// 绑定是为了让内容安全检测能拿到 openid（微信侧要求）；
// 成功后只回 bound=true，前端提示「已绑定」即可。
//
// JSON 键名 bound 与历史契约一致。
type WeChatBindResponse struct {
	// Bound 恒为 true：失败会走统一错误信封，不会返回这个结构。
	Bound bool `json:"bound"`
}

// NewWeChatBindResponse 组装绑定响应；只有成功路径会构造它。
func NewWeChatBindResponse() WeChatBindResponse {
	return WeChatBindResponse{Bound: true}
}
