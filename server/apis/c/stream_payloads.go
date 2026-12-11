package c

// 本文件定义 SSE / WebSocket 事件负载的命名结构体。
//
// 事件负载同样是对前端的契约：键名写错，前端只会静默拿不到值（不报错），
// 所以和 HTTP 响应一样必须用命名结构体，禁止用匿名 map 拼装。
//
// 为什么不直接复用 internal/chat/events.go 的结构体：
//   - chat.ErrorPayload 的 code 字段没有 omitempty，「生成已停止」这类
//     原本只带 message 的 error 事件会凭空多出 "code":0；
//   - chat.DonePayload 带 assistant_message_id / title，而本控制器在
//     停止与失败分支只推 status，用它会让前端多收两个预期外的键；
//   - chat.NoticePayload 只有 message，而「插话未处理」还需要 interjection。
//
// 因此这里按「实际下发的键集合」定义最小结构体，用 omitempty 保证不多发键，
// 事件名（event: xxx）与负载键名保持与历史完全一致。

// StreamErrorPayload 是 SSE error 事件与 WebSocket error 帧的负载。
//
// Code 用 omitempty：用户主动停止时只推文案、没有业务码（旧实现如此），
// 加 omitempty 才能保持「停止分支没有 code 键」这一契约；
// 上游失败等分支的真实错误码都是非零值，会正常下发。
type StreamErrorPayload struct {
	// Code 是业务错误码（如 3001 上游失败）；0 表示不携带错误码，字段被省略。
	Code int `json:"code,omitempty"`
	// Message 是给用户看的错误说明，文案由 chat.StreamErrorText 统一收敛。
	Message string `json:"message"`
}

// StreamDonePayload 是 SSE done 事件与 WebSocket done 帧的负载。
//
// 只带 status：完整收尾信息（assistant_message_id、标题、任务标识）
// 由生成成功路径通过其它事件给出，停止 / 失败分支只有状态可报。
type StreamDonePayload struct {
	// Status 是本轮结束状态：complete / error / stopped。
	Status string `json:"status"`
}

// StreamNoticePayload 是 SSE notice 事件的负载。
//
// 用于「插话未处理」这类需要附带上下文的提示：
// 只给一句 message，用户不知道是哪句话没被处理，所以带上原文。
type StreamNoticePayload struct {
	// Message 是提示文案，直接展示给用户。
	Message string `json:"message"`
	// Interjection 是未被处理的插话原文，让用户知道需要重新发送哪句话。
	Interjection string `json:"interjection"`
}

// InterjectionQueuedPayload 是 WebSocket interjection_queued 帧的负载。
//
// 与 SSE 路径不同：SSE 的插话是独立 HTTP 接口（返回 HTTP 响应），
// 小程序走 WS 帧，所以这里单独定义帧负载。
type InterjectionQueuedPayload struct {
	// ID 是插话记录主键，客户端用它定位「排队中」的临时气泡。
	ID uint `json:"id"`
	// Content 是插话正文，回显给客户端确认内容没丢。
	Content string `json:"content"`
}
