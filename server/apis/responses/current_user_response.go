package responses

import "deeptalk/internal/user"

// CurrentUserResponse 是「当前登录用户」的包装响应。
//
// 资料修改、补全资料、GET /c/auth/me 三处共用：
// 都只返回当前用户的完整快照，前端拿去刷新本地用户状态。
//
// 有意不叫 UserDetailResponse：后台用户详情（b 端）另有契约
// （含会话数、消息数、额度重置天数等管理字段），分开命名避免共享包重名。
//
// JSON 键名 user 与历史契约一致。
type CurrentUserResponse struct {
	// User 是当前用户快照；头像文字、展示名等派生字段由 NewUser 统一计算。
	User UserResponse `json:"user"`
}

// NewCurrentUserResponse 组装当前用户响应。
// 入参用指针：user.User 约 248 字节，属于 AGENTS.md 第 8 节的大结构体。
func NewCurrentUserResponse(u *user.User) CurrentUserResponse {
	return CurrentUserResponse{User: NewUser(u)}
}
