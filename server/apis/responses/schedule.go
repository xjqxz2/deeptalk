package responses

import (
	"time"

	"deeptalk/internal/schedule"
)

// TaskResponse 是定时任务的响应体。
type TaskResponse struct {
	ID              uint       `json:"id"`                // 主键
	Name            string     `json:"name"`              // 任务名
	Status          string     `json:"status"`            // active / terminated
	IntervalSeconds int        `json:"interval_seconds"`  // 执行间隔（秒）
	Condition       string     `json:"condition"`         // 完成条件
	Prompt          string     `json:"prompt"`            // 每轮执行的指令
	MaxRuns         int        `json:"max_runs"`          // 最大执行次数，0 表示不限
	RunCount        int        `json:"run_count"`         // 已执行次数
	NextRunAt       time.Time  `json:"next_run_at"`       // 下次执行时间
	LastRunAt       *time.Time `json:"last_run_at"`       // 最近执行时间
	LastResult      string     `json:"last_result"`       // 最近一轮结果
	TerminatedBy    string     `json:"terminated_reason"` // 终止原因
	ConversationID  uint       `json:"conversation_id"`   // 创建任务所在的会话
	CreatedAt       time.Time  `json:"created_at"`        // 创建时间
}

// NewTask 构造任务响应；只读入参。
func NewTask(task *schedule.Task) TaskResponse {
	if task == nil {
		return TaskResponse{}
	}
	return TaskResponse{
		ID:              task.ID,
		Name:            task.Name,
		Status:          task.Status,
		IntervalSeconds: task.IntervalSeconds,
		Condition:       task.Condition,
		Prompt:          task.Prompt,
		MaxRuns:         task.MaxRuns,
		RunCount:        task.RunCount,
		NextRunAt:       task.NextRunAt,
		LastRunAt:       task.LastRunAt,
		LastResult:      task.LastResult,
		TerminatedBy:    task.TerminatedReason,
		ConversationID:  task.ConversationID,
		CreatedAt:       task.CreatedAt,
	}
}

// TaskRunResponse 是一条执行记录。
type TaskRunResponse struct {
	ID           uint      `json:"id"`            // 主键
	RanAt        time.Time `json:"ran_at"`        // 执行时间
	Result       string    `json:"result"`        // 本轮结果
	ConditionMet bool      `json:"condition_met"` // 是否满足完成条件
	Error        string    `json:"error"`         // 失败原因
}

// NewTaskRun 构造执行记录响应。
func NewTaskRun(run *schedule.Run) TaskRunResponse {
	if run == nil {
		return TaskRunResponse{}
	}
	return TaskRunResponse{
		ID: run.ID, RanAt: run.RanAt, Result: run.Result,
		ConditionMet: run.ConditionMet, Error: run.Error,
	}
}
