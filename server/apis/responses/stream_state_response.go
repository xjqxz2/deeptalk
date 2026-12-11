package responses

// StreamStateResponse 是「当前会话是否有后台生成」的查询响应。
//
// 生成与 HTTP 连接解耦后，断线不代表生成停止；前端进入会话时先问一次，
// 决定要不要等后台那一轮跑完再刷新消息，还是直接渲染已有消息。
//
// JSON 键名 running / seq 与历史契约一致。
type StreamStateResponse struct {
	// Running 表示当前是否有正在进行的生成（断线后台跑也算）。
	Running bool `json:"running"`
	// Seq 是缓冲里已产生的最大事件序号，断线重连时作为 last_seq 传回，
	// 服务端据此补发漏掉的事件；没有进行中的生成时为 0。
	Seq int `json:"seq"`
}

// NewStreamStateResponse 组装生成状态响应。
// 两个字段都直接透传，不做换算：seq 的单位就是事件条数（不是字节）。
func NewStreamStateResponse(running bool, seq int) StreamStateResponse {
	return StreamStateResponse{Running: running, Seq: seq}
}
