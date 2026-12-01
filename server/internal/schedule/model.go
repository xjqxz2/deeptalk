// Package schedule 实现用户级的定时任务：按固定间隔执行一段指令，
// 每轮结束后由模型判定「完成条件」是否已满足，满足即终止，不再触发。
package schedule

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// 任务状态。
const (
	StatusActive     = "active"     // 运行中，到点会触发
	StatusTerminated = "terminated" // 已终止，不再触发（完成条件命中或手动停止）
)

// 终止原因。
const (
	ReasonConditionMet = "condition_met" // 完成条件命中
	ReasonMaxRuns      = "max_runs"      // 达到最大执行次数
	ReasonManual       = "manual"        // 用户手动停止
)

// MinIntervalSeconds 是最短执行间隔：5 分钟。
// 再短的话模型调用成本与上游压力都不划算，也容易被当成刷接口。
const MinIntervalSeconds = 300

// Task 是一条定时任务。
type Task struct {
	ID                uint       `gorm:"primaryKey" json:"id"`                                  // 主键
	UserID            uint       `gorm:"index;not null" json:"-"`                               // 归属用户
	ConversationID    uint       `gorm:"index;not null" json:"conversation_id"`                 // 创建任务所在的会话（用于对话内标识）
	RunConversationID uint       `gorm:"index;not null;default:0" json:"-"`                     // 每次执行写入的独立会话，避免污染原对话
	Name              string     `gorm:"size:64;not null" json:"name"`                          // 任务名
	Prompt            string     `gorm:"type:text;not null" json:"prompt"`                      // 每轮执行的指令
	IntervalSeconds   int        `gorm:"not null" json:"interval_seconds"`                      // 执行间隔（秒），≥300
	Condition         string     `gorm:"type:text;not null" json:"condition"`                   // 完成条件（自然语言，由模型判定）
	MaxRuns           int        `gorm:"not null;default:0" json:"max_runs"`                    // 最大执行次数，0 表示不限
	Status            string     `gorm:"size:16;not null;default:'active';index" json:"status"` // active / terminated
	RunCount          int        `gorm:"not null;default:0" json:"run_count"`                   // 已执行次数
	NextRunAt         time.Time  `gorm:"index;not null" json:"next_run_at"`                     // 下次执行时间
	LastRunAt         *time.Time `json:"last_run_at"`                                           // 最近执行时间
	LastResult        string     `gorm:"type:text;not null;default:''" json:"last_result"`      // 最近一轮的结果摘要
	TerminatedReason  string     `gorm:"size:32;not null;default:''" json:"terminated_reason"`  // 终止原因
	CreatedAt         time.Time  `gorm:"index" json:"created_at"`                               // 创建时间
	UpdatedAt         time.Time  `json:"updated_at"`                                            // 更新时间
}

// Run 是一次执行记录，用于在任务详情里回看历史。
type Run struct {
	ID           uint      `gorm:"primaryKey" json:"id"`                        // 主键
	TaskID       uint      `gorm:"index;not null" json:"task_id"`               // 所属任务
	UserID       uint      `gorm:"index;not null" json:"-"`                     // 归属用户
	RanAt        time.Time `gorm:"index;not null" json:"ran_at"`                // 执行时间
	Result       string    `gorm:"type:text;not null;default:''" json:"result"` // 本轮输出摘要
	ConditionMet bool      `gorm:"not null;default:false" json:"condition_met"` // 本轮是否判定为完成
	Error        string    `gorm:"size:255;not null;default:''" json:"error"`   // 执行失败原因
}

// Migrate 建表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Task{}, &Run{})
}

// ---------- 数据访问 ----------

// dalCreateTask 新建任务。用 Select("*") 保证零值字段（如 MaxRuns=0）能正确落库。
func dalCreateTask(ctx context.Context, db *gorm.DB, task *Task) error {
	return db.WithContext(ctx).Select("*").Create(task).Error
}

// dalFindTask 按 ID 与归属用户读取，越权返回 gorm.ErrRecordNotFound。
func dalFindTask(ctx context.Context, db *gorm.DB, userID, id uint) (*Task, error) {
	var task Task
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&task).Error; err != nil {
		return nil, err
	}
	return &task, nil
}

// dalListTasks 返回某用户的全部任务，最近创建的在前。
func dalListTasks(ctx context.Context, db *gorm.DB, userID uint) ([]Task, error) {
	var items []Task
	err := db.WithContext(ctx).Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

// dalDueTasks 返回到点且仍在运行的任务；now 由调用方传入便于测试。
func dalDueTasks(ctx context.Context, db *gorm.DB, now time.Time, limit int) ([]Task, error) {
	var items []Task
	err := db.WithContext(ctx).
		Where("status = ? AND next_run_at <= ?", StatusActive, now).
		Order("next_run_at ASC").Limit(limit).Find(&items).Error
	return items, err
}

// dalUpdateTaskRun 记录一次执行结果并推进下次时间或终止任务。
func dalUpdateTaskRun(ctx context.Context, db *gorm.DB, id uint, run RunUpdate) error {
	return db.WithContext(ctx).Model(&Task{}).Where("id = ?", id).Updates(map[string]any{
		"run_count":         gorm.Expr("run_count + 1"),
		"last_run_at":       run.RanAt,
		"last_result":       run.Result,
		"next_run_at":       run.NextRunAt,
		"status":            run.Status,
		"terminated_reason": run.TerminatedReason,
	}).Error
}

// RunUpdate 是一次执行后要写回任务的字段。
type RunUpdate struct {
	RanAt            time.Time // 本次执行时间
	Result           string    // 结果摘要
	NextRunAt        time.Time // 下次执行时间
	Status           string    // 新状态
	TerminatedReason string    // 终止原因（终止时填）
}

// dalTerminateTask 手动终止任务。
func dalTerminateTask(ctx context.Context, db *gorm.DB, id uint, reason string) error {
	return db.WithContext(ctx).Model(&Task{}).Where("id = ?", id).Updates(map[string]any{
		"status":            StatusTerminated,
		"terminated_reason": reason,
	}).Error
}

// dalDeleteTask 删除任务及其执行记录。
func dalDeleteTask(ctx context.Context, db *gorm.DB, id uint) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("task_id = ?", id).Delete(&Run{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&Task{}).Error
	})
}

// dalCreateRun 写入一条执行记录。
func dalCreateRun(ctx context.Context, db *gorm.DB, run *Run) error {
	return db.WithContext(ctx).Select("*").Create(run).Error
}

// dalListRuns 返回某任务最近若干条执行记录，最新的在前。
func dalListRuns(ctx context.Context, db *gorm.DB, taskID uint, limit int) ([]Run, error) {
	var items []Run
	err := db.WithContext(ctx).Where("task_id = ?", taskID).
		Order("ran_at DESC, id DESC").Limit(limit).Find(&items).Error
	return items, err
}

// dalCountActiveTasks 统计用户运行中的任务数，用于配额。
func dalCountActiveTasks(ctx context.Context, db *gorm.DB, userID uint) (int64, error) {
	var total int64
	err := db.WithContext(ctx).Model(&Task{}).
		Where("user_id = ? AND status = ?", userID, StatusActive).Count(&total).Error
	return total, err
}
