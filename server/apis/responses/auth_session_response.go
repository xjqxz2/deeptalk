package responses

import "deeptalk/internal/user"

// AuthSessionResponse 是「登录成功后建立会话」的通用响应。
//
// 邮箱登录、注册、小程序登录三处共用：它们都返回当前用户快照 + 会话 token，
// 区别只在于邮箱登录会额外附带请求签名密钥（sign_key_id / sign_key）。
//
// 为什么不复用 UserResponse：token 只在建立会话这一刻下发，
// 之后 /c/auth/me 之类的接口不该带它，所以契约上必须分开。
//
// JSON 键名 user / token / sign_key_id / sign_key 与历史契约一致：
// sign_key 两个字段只在服务端启用签名且派生成功时出现，其余情况省略，
// 和旧实现「按需往 gin.H 里塞键」的对外形状完全相同。
type AuthSessionResponse struct {
	// User 是当前登录用户快照（不含密码等敏感字段）。
	User UserResponse `json:"user"`
	// Token 是会话令牌；小程序 / APP 无法可靠保存 Cookie，靠它放进请求头。
	Token string `json:"token"`
	// SignKeyID 是会话签名密钥的标识（写请求的 X-DT-Key），
	// 服务端不存明文；为空表示本次不下发签名密钥（功能关闭）。
	SignKeyID string `json:"sign_key_id,omitempty"`
	// SignKey 是由服务端主密钥派生、以十六进制下发的签名密钥；
	// 客户端只存在内存里，用于给写请求算 HMAC。
	SignKey string `json:"sign_key,omitempty"`
}

// NewAuthSessionResponse 组装登录会话响应。
//
// 签名密钥不在这里生成：它依赖 ctx 里的会话 token 且可能因功能关闭而缺失，
// 由控制器调用 attachSignKey 后回填两个字段，构造器只负责稳定形状。
func NewAuthSessionResponse(u *user.User, token string) AuthSessionResponse {
	return AuthSessionResponse{User: NewUser(u), Token: token}
}
