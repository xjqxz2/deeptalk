package responses

import "deeptalk/internal/schedule"

// TaskDetailResponse 是单个定时任务的包装响应。
//
// 手动停止任务后回这个结构：前端用返回的最终状态（status=terminated、
// terminated_reason=manual）就地更新列表与详情，不需要再拉一次。
// 注意它不含执行记录；详情页（GET /c/tasks/:id）用 TaskRunsResponse。
//
// JSON 键名 task 与历史契约一致。
type TaskDetailResponse struct {
	// Task 是任务的当前状态，含终止原因与最近一轮结果。
	Task TaskResponse `json:"task"`
}

// NewTaskDetailResponse 组装单个任务响应。
func NewTaskDetailResponse(task *schedule.Task) TaskDetailResponse {
	return TaskDetailResponse{Task: NewTask(task)}
}
