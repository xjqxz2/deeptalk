package schedule

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"deeptalk/internal/user"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeRunner 记录被调用的次数，并按预设结果回答判定。
type fakeRunner struct {
	mu           sync.Mutex
	runCalls     int
	judgeCalls   int
	runResult    string
	runErr       error
	judgeMet     bool
	judgeErr     error
	ensureCalls  int
	ensureID     uint
	deliverCalls int
	delivered    []string
}

func (f *fakeRunner) EnsureConversation(ctx context.Context, userID uint, title string) (uint, error) {
	f.mu.Lock()
	f.ensureCalls++
	f.mu.Unlock()
	return f.ensureID, nil
}

func (f *fakeRunner) DeliverResult(ctx context.Context, userID, conversationID uint, taskName, result string, met bool, reason string) error {
	f.mu.Lock()
	f.deliverCalls++
	f.delivered = append(f.delivered, result)
	f.mu.Unlock()
	return nil
}

func (f *fakeRunner) RunTask(ctx context.Context, userID, conversationID uint, prompt string) (string, error) {
	f.mu.Lock()
	f.runCalls++
	f.mu.Unlock()
	return f.runResult, f.runErr
}

func (f *fakeRunner) JudgeCondition(ctx context.Context, userID uint, condition, result string) (bool, error) {
	f.mu.Lock()
	f.judgeCalls++
	f.mu.Unlock()
	return f.judgeMet, f.judgeErr
}

// newTestService 建独立内存库并返回服务与一个免费版用户。
func newTestService(t *testing.T, runner Runner) (*Service, *user.User) {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(db, runner), &user.User{ID: 1, Plan: user.PlanFree}
}

// baseInput 返回一个合法的创建入参，测试按需改动某个字段。
func baseInput() CreateInput {
	return CreateInput{
		Name:            "股价提醒",
		Prompt:          "查询某股票当前价格",
		IntervalSeconds: 600,
		Condition:       "价格跌破 100 元",
		ConversationID:  9,
	}
}

// TestCreateRejectsNoCondition 没有完成条件的任务必须被拒绝（不允许永久运行）。
func TestCreateRejectsNoCondition(t *testing.T) {
	svc, u := newTestService(t, &fakeRunner{})
	in := baseInput()
	in.Condition = "   "
	if _, err := svc.Create(context.Background(), u, in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty condition should be rejected, got %v", err)
	}
}

// TestCreateRejectsShortInterval 少于 5 分钟的间隔必须被拒绝。
func TestCreateRejectsShortInterval(t *testing.T) {
	svc, u := newTestService(t, &fakeRunner{})
	in := baseInput()
	in.IntervalSeconds = 299
	if _, err := svc.Create(context.Background(), u, in); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("interval < 300 should be rejected, got %v", err)
	}
	// 正好 300 秒应当允许
	in.IntervalSeconds = 300
	if _, err := svc.Create(context.Background(), u, in); err != nil {
		t.Fatalf("interval = 300 should be accepted: %v", err)
	}
}

// TestCreateQuota 免费版最多 3 个运行中的任务。
func TestCreateQuota(t *testing.T) {
	svc, u := newTestService(t, &fakeRunner{})
	ctx := context.Background()
	for i := 0; i < FreeActiveLimit; i++ {
		in := baseInput()
		in.Name = fmt.Sprintf("任务%d", i)
		if _, err := svc.Create(ctx, u, in); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	in := baseInput()
	in.Name = "超限"
	if _, err := svc.Create(ctx, u, in); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("4th task should exceed quota, got %v", err)
	}
}

// TestTickTerminatesWhenConditionMet 条件满足后任务终止，不再触发。
func TestTickTerminatesWhenConditionMet(t *testing.T) {
	runner := &fakeRunner{runResult: "当前价格 99 元", judgeMet: true}
	svc, u := newTestService(t, runner)
	ctx := context.Background()
	task, err := svc.Create(ctx, u, baseInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// 把下次执行时间提前到过去，模拟到点
	svc.db.Model(&Task{}).Where("id = ?", task.ID).
		Update("next_run_at", time.Now().Add(-time.Minute))

	if n := svc.Tick(ctx, time.Now(), 10); n != 1 {
		t.Fatalf("expected 1 executed task, got %d", n)
	}
	got, err := svc.Get(ctx, u.ID, task.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != StatusTerminated || got.TerminatedReason != ReasonConditionMet {
		t.Fatalf("task should be terminated by condition, got %s/%s", got.Status, got.TerminatedReason)
	}
	if got.RunCount != 1 {
		t.Fatalf("run count = %d, want 1", got.RunCount)
	}
	// 终止后再扫描不应再执行
	svc.db.Model(&Task{}).Where("id = ?", task.ID).Update("next_run_at", time.Now().Add(-time.Minute))
	if n := svc.Tick(ctx, time.Now(), 10); n != 0 {
		t.Fatalf("terminated task must not run again, executed %d", n)
	}
	if runner.runCalls != 1 {
		t.Fatalf("runner called %d times, want 1", runner.runCalls)
	}
}

// TestTickKeepsRunningWhenConditionNotMet 条件未满足则继续，并推进下次时间。
func TestTickKeepsRunningWhenConditionNotMet(t *testing.T) {
	runner := &fakeRunner{runResult: "当前价格 120 元", judgeMet: false}
	svc, u := newTestService(t, runner)
	ctx := context.Background()
	task, _ := svc.Create(ctx, u, baseInput())
	svc.db.Model(&Task{}).Where("id = ?", task.ID).Update("next_run_at", time.Now().Add(-time.Minute))
	svc.Tick(ctx, time.Now(), 10)

	got, _ := svc.Get(ctx, u.ID, task.ID)
	if got.Status != StatusActive {
		t.Fatalf("task should keep running, got %s", got.Status)
	}
	if !got.NextRunAt.After(time.Now()) {
		t.Fatalf("next run should be in the future, got %v", got.NextRunAt)
	}
}

// TestJudgeErrorDoesNotTerminate 判定失败不能当成完成，否则任务会被误终止。
func TestJudgeErrorDoesNotTerminate(t *testing.T) {
	runner := &fakeRunner{runResult: "结果", judgeErr: errors.New("upstream down")}
	svc, u := newTestService(t, runner)
	ctx := context.Background()
	task, _ := svc.Create(ctx, u, baseInput())
	svc.db.Model(&Task{}).Where("id = ?", task.ID).Update("next_run_at", time.Now().Add(-time.Minute))
	svc.Tick(ctx, time.Now(), 10)

	got, _ := svc.Get(ctx, u.ID, task.ID)
	if got.Status != StatusActive {
		t.Fatalf("judge failure must not terminate the task, got %s", got.Status)
	}
}

// TestMaxRunsFallback 达到最大次数时兜底终止。
func TestMaxRunsFallback(t *testing.T) {
	runner := &fakeRunner{runResult: "结果", judgeMet: false}
	svc, u := newTestService(t, runner)
	ctx := context.Background()
	in := baseInput()
	in.MaxRuns = 1
	task, _ := svc.Create(ctx, u, in)
	svc.db.Model(&Task{}).Where("id = ?", task.ID).Update("next_run_at", time.Now().Add(-time.Minute))
	svc.Tick(ctx, time.Now(), 10)

	got, _ := svc.Get(ctx, u.ID, task.ID)
	if got.Status != StatusTerminated || got.TerminatedReason != ReasonMaxRuns {
		t.Fatalf("should terminate by max runs, got %s/%s", got.Status, got.TerminatedReason)
	}
}

// TestIsolation 别人不能读、停、删自己的任务。
func TestIsolation(t *testing.T) {
	svc, u := newTestService(t, &fakeRunner{})
	ctx := context.Background()
	task, _ := svc.Create(ctx, u, baseInput())
	other := &user.User{ID: 2, Plan: user.PlanPro}
	if _, err := svc.Get(ctx, other.ID, task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user get should fail, got %v", err)
	}
	if _, err := svc.Stop(ctx, other.ID, task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user stop should fail, got %v", err)
	}
	if err := svc.Delete(ctx, other.ID, task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete should fail, got %v", err)
	}
}

// TestDeliversResultToConversation 任务跑完必须把结果投递回创建它的会话，
// 否则用户在那个对话里看不到任何执行痕迹（历史 bug）。
func TestDeliversResultToConversation(t *testing.T) {
	runner := &fakeRunner{runResult: "当前价格 98 元", judgeMet: false}
	svc, u := newTestService(t, runner)
	ctx := context.Background()
	task, err := svc.Create(ctx, u, baseInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.db.Model(&Task{}).Where("id = ?", task.ID).Update("next_run_at", time.Now().Add(-time.Minute))
	svc.Tick(ctx, time.Now(), 10)

	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.deliverCalls != 1 {
		t.Fatalf("deliver called %d times, want 1", runner.deliverCalls)
	}
	if len(runner.delivered) != 1 || runner.delivered[0] != "当前价格 98 元" {
		t.Fatalf("delivered = %v", runner.delivered)
	}
}
