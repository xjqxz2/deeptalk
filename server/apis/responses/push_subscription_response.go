package responses

// PushSubscriptionResponse 是订阅 / 退订通知的响应。
//
// 订阅与退订都用 {subscribed: bool} 表示操作后的状态：
// 订阅成功回 true，退订成功回 false，前端据此切换开关图标。
//
// JSON 键名 subscribed 与历史契约一致。
type PushSubscriptionResponse struct {
	// Subscribed 是操作后的订阅状态；失败会走统一错误信封，不会返回这个结构。
	Subscribed bool `json:"subscribed"`
}

// NewPushSubscriptionResponse 组装订阅状态响应。
// subscribed 由调用方按「订阅=true / 退订=false」传入。
func NewPushSubscriptionResponse(subscribed bool) PushSubscriptionResponse {
	return PushSubscriptionResponse{Subscribed: subscribed}
}
