package responses

import "deeptalk/internal/schedule"

// TaskListResponse 是「定时任务管理」列表响应。
//
// 列表只回任务概况（TaskResponse），执行记录要进详情页再按需拉，
// 避免一次把几十条 run 都塞进列表。
//
// JSON 键名 items 与历史契约一致。
type TaskListResponse struct {
	// Items 是任务列表；始终是数组（不是 null），空列表前端显示引导文案。
	Items []TaskResponse `json:"items"`
}

// NewTaskListResponse 由领域模型批量组装列表响应。
// 入参用 slice 头部，循环里逐项取指针，不复制 schedule.Task 本体。
func NewTaskListResponse(items []schedule.Task) TaskListResponse {
	out := make([]TaskResponse, 0, len(items))
	for i := range items {
		out = append(out, NewTask(&items[i]))
	}
	return TaskListResponse{Items: out}
}
