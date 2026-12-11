package responses

import "deeptalk/internal/user"

// UserDetailResponse 是「单个用户」的响应外壳。
//
// 后台的用户详情与所有账号写操作（额度、套餐、限流、角色、指定模型、建号）
// 都返回同一个形状 {user: {...}}，前端 admin.ts 统一按 {user: User} 读取，
// 所以外层键名 user 也是契约的一部分，单独定义外壳而不是直接返回 UserResponse。
type UserDetailResponse struct {
	// User 是完整账号信息；写操作返回落库后的最新值，前端直接覆盖本地状态。
	User UserResponse `json:"user"`
}

// NewUserDetailResponse 组装单个用户响应（写操作场景，不含会话 / 消息统计）。
func NewUserDetailResponse(u *user.User) UserDetailResponse {
	return UserDetailResponse{User: NewUser(u)}
}

// NewUserDetailResponseWithCounts 组装用户详情响应，额外带上会话数、消息数与额度重置天数。
//
// 这三个字段只有详情页要看：列表页只批量补会话数，
// 详情页才值得多查两次统计，避免列表页 N+1 查询。
func NewUserDetailResponseWithCounts(u *user.User, conversationCount, messageCount int64, quotaResetDays int) UserDetailResponse {
	out := NewUserDetailResponse(u)
	out.User.ConversationCount = conversationCount
	out.User.MessageCount = messageCount
	out.User.QuotaResetDays = quotaResetDays
	return out
}
