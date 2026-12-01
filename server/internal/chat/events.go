package chat

import "time"

// 本文件定义流式事件（SSE）的负载结构体。
// 用结构体而不是 map 的原因：
//   1. 字段名写错时编译期就能发现，map 只会在运行时悄悄少一个字段；
//   2. 每个事件的契约在类型上写清楚，前端对接时不用去猜；
//   3. 编码分配比 map 少（实测 6 allocs → 1 alloc），但这不是主要目的。

// DeltaPayload 是 delta 与 reasoning 事件的负载。
// 两个事件同形状：都是「一段增量文本」。
type DeltaPayload struct {
	Delta string `json:"delta"` // 增量文本
}

// EmptyPayload 用于只表示状态变化、没有字段的事件（如 reasoning_reset），编码结果为 {}。
type EmptyPayload struct{}

// SearchPayload 是 search 事件：告知前端正在检索。
type SearchPayload struct {
	Status string `json:"status"` // 目前只有 searching
}

// NoticePayload 是 notice 事件：给用户看的一句提示。
type NoticePayload struct {
	Message string `json:"message"` // 提示文案
}

// ToolResultPayload 是 tool_result 事件：某个工具调用结束。
type ToolResultPayload struct {
	ID string `json:"id"` // 对应的 tool_call id
	OK bool   `json:"ok"` // 是否成功
}

// ToolCallPayload 是 tool_call 事件：模型请求调用工具。
// Input 是工具入参，形状由具体工具决定，所以保持 any。
type ToolCallPayload struct {
	ID    string `json:"id"`    // 本次调用 id
	Name  string `json:"name"`  // 工具名
	Kind  string `json:"kind"`  // 工具类别：ssh / mcp / search …
	Input any    `json:"input"` // 入参
}

// SourcesPayload 是 sources 事件：本轮的引用来源。
type SourcesPayload struct {
	Items any `json:"items"` // 来源列表，元素形状见 search 模块
}

// UsagePayload 是 usage 事件：本轮的 token 与耗时统计。
type UsagePayload struct {
	CachedTokens   int   `json:"cached_tokens"`    // 命中缓存的输入 tokens
	CostMilliCents int64 `json:"cost_milli_cents"` // 费用，单位 milli-cents
	InputTokens    int   `json:"input_tokens"`     // 输入 tokens
	OutputTokens   int   `json:"output_tokens"`    // 输出 tokens
	TotalTokens    int   `json:"total_tokens"`     // 合计 tokens
	DurationMS     int   `json:"duration_ms"`      // 本轮耗时（毫秒）
	TokensPerSec   int   `json:"tokens_per_sec"`   // 生成速度
	CharacterCount int   `json:"character_count"`  // 正文字符数
}

// ErrorPayload 是 error 事件：本轮失败的统一错误。
type ErrorPayload struct {
	Code    int    `json:"code"`    // 业务错误码
	Message string `json:"message"` // 可展示的错误说明
}

// DonePayload 是 done 事件：本轮结束。
type DonePayload struct {
	AssistantMessageID uint   `json:"assistant_message_id"`  // 助手消息主键
	Status             string `json:"status"`                // complete / error / stopped
	Title              string `json:"title"`                 // 会话标题
	TaskMarker         string `json:"task_marker,omitempty"` // 本轮创建的定时任务标识，前端据此即时显示徽标
}

// ActivityPayload 是 activity 事件：工具执行过程的简述，用于界面上的进度提示。
type ActivityPayload struct {
	Status string `json:"status"`           // 状态：running / found / opening …
	Label  string `json:"label"`            // 主文案
	Detail string `json:"detail,omitempty"` // 细节
	URL    string `json:"url,omitempty"`    // 相关地址
}

// A2UIPayload 是 a2ui 事件：模型生成的界面卡片批次。
type A2UIPayload struct {
	Messages any `json:"messages"` // 卡片消息列表
}

// MetaUserMessage 是 meta 事件里携带的用户消息快照。
type MetaUserMessage struct {
	ID           uint      `json:"id"`           // 消息主键
	Role         string    `json:"role"`         // 角色
	Content      string    `json:"content"`      // 正文
	Status       string    `json:"status"`       // 状态
	CreatedAt    time.Time `json:"created_at"`   // 创建时间
	InputTokens  int       `json:"input_tokens"` // 输入 tokens
	Attachments  any       `json:"attachments"`  // 附件列表
	Interjection bool      `json:"interjection"` // 是否是插话
}

// MetaPayload 是 meta 事件：本轮开始时的必要信息。
type MetaPayload struct {
	ConversationID     uint            `json:"conversation_id"`      // 会话主键
	AssistantMessageID uint            `json:"assistant_message_id"` // 助手消息主键
	UserMessageID      uint            `json:"user_message_id"`      // 用户消息主键
	UserMessage        MetaUserMessage `json:"user_message"`         // 用户消息快照
	ModelName          string          `json:"model_name"`           // 模型展示名
	ModelID            uint            `json:"model_id"`             // 模型主键
	Title              string          `json:"title"`                // 会话标题
	DeepThinking       bool            `json:"deep_thinking"`        // 是否开启深度思考
	WebSearch          bool            `json:"web_search"`           // 本轮是否联网检索
}
