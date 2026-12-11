package responses

import "deeptalk/internal/schedule"

// TaskRunsResponse 是「任务详情 + 最近执行记录」的响应。
//
// 详情页要同时展示任务本身与它最近跑过的几轮，分两次请求会让页面闪一下，
// 所以一次打包返回。执行记录最多 20 条（服务层限制），避免详情响应过大。
//
// JSON 键名 task / runs 与历史契约一致。
type TaskRunsResponse struct {
	// Task 是任务本身（状态、完成条件、下次执行时间等）。
	Task TaskResponse `json:"task"`
	// Runs 是最近执行记录，按时间倒序；始终是数组（不是 null），
	// 空数组表示任务还没跑过，前端显示「暂无执行记录」。
	Runs []TaskRunResponse `json:"runs"`
}

// NewTaskRunsResponse 组装任务详情与执行记录。
//
// runs 为 nil 时归一化成空数组：nil slice 编码成 null 会让前端遍历报错。
func NewTaskRunsResponse(task *schedule.Task, runs []schedule.Run) TaskRunsResponse {
	out := make([]TaskRunResponse, 0, len(runs))
	for i := range runs {
		out = append(out, NewTaskRun(&runs[i]))
	}
	return TaskRunsResponse{Task: NewTask(task), Runs: out}
}
