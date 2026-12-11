package responses

import "deeptalk/internal/user"

// UserListResponse 是后台用户列表响应：当前页用户、筛选总数、分页信息与统计卡。
//
// 对应前端 ui/b/src/services/admin.ts 的 UserListData 与 GET /b/users。
type UserListResponse struct {
	// Items 是当前页用户，排序由请求参数 sort 决定；没有数据时返回空数组而不是 null。
	Items []UserResponse `json:"items"`
	// Total 是命中筛选条件的总条数（不是当前页条数），分页器用它算总页数。
	Total int64 `json:"total"`
	// Page 是当前页码，从 1 开始，原样回传请求里的 page。
	Page int `json:"page"`
	// PageSize 是每页条数，原样回传请求里的 page_size，便于前端对齐分页器状态。
	PageSize int `json:"page_size"`
	// Stats 是全局统计卡数据，口径与 GET /b/users/stats 相同；
	// 放在列表响应里是为了翻页时少发一次请求，它不随当前页变化。
	Stats user.Stats `json:"stats"`
}

// NewUserListResponse 组装后台用户列表响应。
//
// conversationCounts 是「用户 ID → 会话数」的批量查询结果，由控制器先调
// chat 服务拿到后传入：响应层只做映射，不直接依赖业务服务、不发起查询。
func NewUserListResponse(items []user.User, conversationCounts map[uint]int64, total int64, page, pageSize int, stats user.Stats) UserListResponse {
	out := UserListResponse{
		Items:    make([]UserResponse, 0, len(items)),
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Stats:    stats,
	}
	for i := range items {
		item := NewUser(&items[i])
		// 列表页只补会话数；消息数与额度重置天数只在详情接口计算，避免列表 N+1。
		item.ConversationCount = conversationCounts[items[i].ID]
		out.Items = append(out.Items, item)
	}
	return out
}
