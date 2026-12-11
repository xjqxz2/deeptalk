package responses

// StreamStopResponse 是「停止生成」的响应。
//
// 生成已经和 HTTP 连接解耦：断开 SSE 不会停生成，必须显式调停止接口，
// 否则会继续烧 token。stopped=false 表示调用时本来就没有在生成，
// 这不是错误（幂等），前端刷新一下状态即可。
//
// JSON 键名 stopped 与历史契约一致。
type StreamStopResponse struct {
	// Stopped 表示本次调用是否真的取消了一轮生成；false 表示当时没有生成在跑。
	Stopped bool `json:"stopped"`
}

// NewStreamStopResponse 组装停止响应。
func NewStreamStopResponse(stopped bool) StreamStopResponse {
	return StreamStopResponse{Stopped: stopped}
}
