package responses

// UserPasswordResetResponse 是管理员重置用户密码后的响应。
//
// 新密码只在这一次响应里出现：库里存的是哈希，之后任何接口都取不回明文，
// 所以必须提示管理员立即转交给用户。
type UserPasswordResetResponse struct {
	// Password 是刚生成的随机明文密码，仅本次返回，刷新后不可再取。
	Password string `json:"password"`
	// ExpiresHint 是给管理员看的固定提示语。
	// 放在服务端返回里而不是前端各写一份，是为了所有入口口径一致、改文案只改一处。
	ExpiresHint string `json:"expires_hint"`
}

// NewUserPasswordResetResponse 组装重置密码响应。
func NewUserPasswordResetResponse(password string) UserPasswordResetResponse {
	return UserPasswordResetResponse{
		Password:    password,
		ExpiresHint: "仅显示一次，请立即转交用户",
	}
}
