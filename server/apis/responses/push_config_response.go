package responses

// PushConfigResponse 是「生成完成通知」的配置响应。
//
// 前端用它决定要不要展示通知开关、用公钥调 pushManager.subscribe。
// 通知是可选能力：未配置 VAPID 密钥或读取失败时也返回 200 + enabled=false，
// 让前端隐藏入口，而不是弹一屏报错（iOS 上尤其明显，缺条件完全不报错）。
//
// JSON 键名 enabled / public_key / subscribed 与历史契约一致。
type PushConfigResponse struct {
	// Enabled 表示服务端推送能力是否可用；false 时前端隐藏通知入口。
	Enabled bool `json:"enabled"`
	// PublicKey 是 VAPID 公钥（base64url），订阅时作为 applicationServerKey；
	// Enabled=false 时为空串，前端不要拿它去订阅。
	PublicKey string `json:"public_key"`
	// Subscribed 表示当前设备/账号是否已有订阅。
	//
	// 用 *bool 而不是 bool：历史响应在「推送未启用 / 公钥读取失败」两个分支
	// 根本不带 subscribed 键，只有正常分支才带。指针 + omitempty 能原样保留
	// 「没有这个键」与「明确未订阅」的区别，不改变前端契约
	// （前端定义是 subscribed?: boolean，缺键按 undefined 处理）。
	Subscribed *bool `json:"subscribed,omitempty"`
}

// NewPushConfigResponse 组装推送配置响应。
//
// subscribed 传 nil 表示「这次响应不带订阅状态」（推送未启用或读不到配置）；
// 传非 nil 表示服务端确认了订阅状态，false 也要如实下发。
func NewPushConfigResponse(enabled bool, publicKey string, subscribed *bool) PushConfigResponse {
	return PushConfigResponse{Enabled: enabled, PublicKey: publicKey, Subscribed: subscribed}
}
