package schedule

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"deeptalk/internal/user"

	"gorm.io/gorm"
)

// 业务错误。
var (
	ErrNotFound      = errors.New("task not found") // 任务不存在或不属于当前用户
	ErrInvalidInput  = errors.New("invalid input")  // 参数不合法（间隔太短、缺完成条件等）
	ErrQuotaExceeded = errors.New("quota exceeded") // 运行中的任务数超过上限
)

// 配额：免费版最多 3 个运行中的任务，其余套餐 20 个。
// 定时任务每轮都要调一次模型，给太高的上限对免费用户和上游都不友好。
const (
	FreeActiveLimit   = 3
	OtherActiveLimit  = 20
	maxPromptRunes    = 2000 // 单条指令上限
	maxConditionRunes = 500  // 完成条件上限
	maxResultRunes    = 2000 // 单轮结果摘要上限
)

// Runner 是执行一轮任务的能力，由 chat 模块实现。
// 定义在消费方：本包只关心「跑一轮并拿到文本」，不关心它内部怎么调模型。
type Runner interface {
	// EnsureConversation 为任务创建一个专用会话（首次执行时调用），返回会话 ID。
	// 任务结果写在这里，不污染用户创建任务时的原对话。
	EnsureConversation(ctx context.Context, userID uint, title string) (uint, error)
	// RunTask 在指定会话里执行一段指令，返回本轮的输出文本。
	RunTask(ctx context.Context, userID, conversationID uint, prompt string) (string, error)
	// DeliverResult 把一轮结果作为一条助手消息追加到用户当初创建任务的那个会话，
	// 让对话里能立刻看到任务产出，而不是只躺在任务页里。
	DeliverResult(ctx context.Context, userID, conversationID uint, taskName, result string, met bool, reason string) error
	// JudgeCondition 让模型判断完成条件是否已满足。返回 true 表示任务可以终止。
	JudgeCondition(ctx context.Context, userID uint, condition, result string) (bool, error)
}

// Service 提供任务的增删改查与执行编排。
type Service struct {
	db     *gorm.DB
	runner Runner
}

// NewService 创建服务。
func NewService(db *gorm.DB, runner Runner) *Service {
	return &Service{db: db, runner: runner}
}

// CreateInput 是创建任务的入参。
type CreateInput struct {
	Name            string // 任务名
	Prompt          string // 每轮执行的指令
	IntervalSeconds int    // 执行间隔（秒）
	Condition       string // 完成条件
	MaxRuns         int    // 最大执行次数，0 表示不限
	ConversationID  uint   // 创建任务所在的会话
}

// Create 创建任务。
// **必须带完成条件**：不允许「没有条件、永远运行」的任务——那等于无限消耗额度。
func (s *Service) Create(ctx context.Context, u *user.User, in CreateInput) (*Task, error) {
	name := strings.TrimSpace(in.Name)
	prompt := strings.TrimSpace(in.Prompt)
	condition := strings.TrimSpace(in.Condition)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return nil, ErrInvalidInput
	}
	if prompt == "" || utf8.RuneCountInString(prompt) > maxPromptRunes {
		return nil, ErrInvalidInput
	}
	if condition == "" || utf8.RuneCountInString(condition) > maxConditionRunes {
		return nil, ErrInvalidInput
	}
	if in.IntervalSeconds < MinIntervalSeconds {
		return nil, ErrInvalidInput
	}
	if in.MaxRuns < 0 {
		return nil, ErrInvalidInput
	}
	// 配额：按「运行中的任务」计，终止的不占名额
	active, err := dalCountActiveTasks(ctx, s.db, u.ID)
	if err != nil {
		return nil, err
	}
	limit := OtherActiveLimit
	if u.Plan == user.PlanFree {
		limit = FreeActiveLimit
	}
	if active >= int64(limit) {
		return nil, ErrQuotaExceeded
	}
	now := time.Now()
	task := &Task{
		UserID:          u.ID,
		ConversationID:  in.ConversationID,
		Name:            name,
		Prompt:          prompt,
		IntervalSeconds: in.IntervalSeconds,
		Condition:       condition,
		MaxRuns:         in.MaxRuns,
		Status:          StatusActive,
		NextRunAt:       now.Add(time.Duration(in.IntervalSeconds) * time.Second),
	}
	if err := dalCreateTask(ctx, s.db, task); err != nil {
		return nil, err
	}
	return task, nil
}

// List 返回用户的全部任务。
func (s *Service) List(ctx context.Context, userID uint) ([]Task, error) {
	return dalListTasks(ctx, s.db, userID)
}

// TasksOfConversation 返回某个会话里创建的任务。
func (s *Service) TasksOfConversation(ctx context.Context, userID, conversationID uint) ([]Task, error) {
	var items []Task
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND conversation_id = ?", userID, conversationID).
		Order("id DESC").Limit(10).Find(&items).Error
	return items, err
}

// Get 返回单条任务。
func (s *Service) Get(ctx context.Context, userID, id uint) (*Task, error) {
	task, err := dalFindTask(ctx, s.db, userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return task, err
}

// Runs 返回任务的执行历史。
func (s *Service) Runs(ctx context.Context, userID, id uint, limit int) ([]Run, error) {
	if _, err := s.Get(ctx, userID, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	return dalListRuns(ctx, s.db, id, limit)
}

// Stop 手动终止任务。
func (s *Service) Stop(ctx context.Context, userID, id uint) (*Task, error) {
	task, err := s.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if task.Status == StatusTerminated {
		return task, nil
	}
	if err := dalTerminateTask(ctx, s.db, id, ReasonManual); err != nil {
		return nil, err
	}
	return s.Get(ctx, userID, id)
}

// Delete 删除任务及其历史。
func (s *Service) Delete(ctx context.Context, userID, id uint) error {
	if _, err := s.Get(ctx, userID, id); err != nil {
		return err
	}
	return dalDeleteTask(ctx, s.db, id)
}

// BindRunConversation 记录任务执行时使用的独立会话。
func (s *Service) BindRunConversation(ctx context.Context, id, conversationID uint) error {
	return s.db.WithContext(ctx).Model(&Task{}).Where("id = ?", id).
		Update("run_conversation_id", conversationID).Error
}

// Tick 执行一轮到期的任务，返回本轮实际执行的数量。
// 由后台调度器周期性调用；单个任务失败不影响其它任务。
func (s *Service) Tick(ctx context.Context, now time.Time, limit int) int {
	if s.runner == nil {
		return 0
	}
	due, err := dalDueTasks(ctx, s.db, now, limit)
	if err != nil {
		return 0
	}
	executed := 0
	for i := range due {
		if ctx.Err() != nil {
			break
		}
		s.runOne(ctx, &due[i])
		executed++
	}
	return executed
}

// runOne 执行单条任务：跑一轮 → 判定条件 → 推进或终止。
func (s *Service) runOne(ctx context.Context, task *Task) {
	// 每次执行都给足时间：模型可能边想边搜
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// 首次执行时建一个专用会话，把后续每轮结果都写进去，
	// 避免任务执行把用户的原对话刷屏。
	conversationID := task.RunConversationID
	if conversationID == 0 {
		created, createErr := s.runner.EnsureConversation(runCtx, task.UserID, "定时任务："+task.Name)
		if createErr == nil && created > 0 {
			conversationID = created
			_ = s.BindRunConversation(ctx, task.ID, created)
			task.RunConversationID = created
		}
	}
	if conversationID == 0 {
		conversationID = task.ConversationID
	}

	result, err := s.runner.RunTask(runCtx, task.UserID, conversationID, task.Prompt)
	now := time.Now()
	if err != nil {
		// 执行失败：记一条错误记录，任务继续，下次照常触发
		_ = dalCreateRun(ctx, s.db, &Run{
			TaskID: task.ID, UserID: task.UserID, RanAt: now,
			Error: truncate(err.Error(), 250),
		})
		next := now.Add(time.Duration(task.IntervalSeconds) * time.Second)
		_ = dalUpdateTaskRun(ctx, s.db, task.ID, RunUpdate{
			RanAt: now, Result: "本轮执行失败：" + truncate(err.Error(), 200),
			NextRunAt: next, Status: StatusActive,
		})
		return
	}

	result = strings.TrimSpace(result)
	if utf8.RuneCountInString(result) > maxResultRunes {
		result = string([]rune(result)[:maxResultRunes])
	}

	// 由模型判定完成条件是否已满足
	met, judgeErr := s.runner.JudgeCondition(ctx, task.UserID, task.Condition, result)
	if judgeErr != nil {
		// 判定失败不能当成「已完成」，否则任务会被误终止
		met = false
	}

	// 结果投递回创建任务的那个会话，用户在原对话里就能看到这次执行
	if task.ConversationID > 0 {
		_ = s.runner.DeliverResult(ctx, task.UserID, task.ConversationID, task.Name, result, met, reasonOf(met, task))
	}

	run := &Run{TaskID: task.ID, UserID: task.UserID, RanAt: now, Result: result, ConditionMet: met}
	_ = dalCreateRun(ctx, s.db, run)

	update := RunUpdate{
		RanAt:     now,
		Result:    result,
		NextRunAt: now.Add(time.Duration(task.IntervalSeconds) * time.Second),
		Status:    StatusActive,
	}
	// 兜底：达到最大次数也终止，避免条件永远不满足的任务无限跑
	if reason := reasonOf(met, task); reason != "" {
		update.Status = StatusTerminated
		update.TerminatedReason = reason
	}
	_ = dalUpdateTaskRun(ctx, s.db, task.ID, update)
}

// reasonOf 计算本轮结束后任务的终止原因；空串表示继续运行。
func reasonOf(met bool, task *Task) string {
	if met {
		return ReasonConditionMet
	}
	if task.MaxRuns > 0 && task.RunCount+1 >= task.MaxRuns {
		return ReasonMaxRuns
	}
	return ""
}

// truncate 按字符截断。
func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max])
}
