package schedule

import (
	"context"
	"log/slog"
	"time"
)

// 调度参数。
const (
	// tickInterval 是扫描到期任务的周期。任务最小间隔是 5 分钟，
	// 每 30 秒扫一次足够及时，开销也可以忽略。
	tickInterval = 30 * time.Second
	// startupDelay 让进程启动后先稳定一会儿再开始跑任务，
	// 避免重启后立刻与正常请求争抢上游。
	startupDelay = 45 * time.Second
	// batchLimit 是单次扫描最多执行的任务数，防止一次积压太多把上游打满。
	batchLimit = 5
)

// Start 启动后台调度器。ctx 取消时退出。
func (s *Service) Start(ctx context.Context) {
	if s.runner == nil {
		slog.Warn("scheduler disabled: no runner bound")
		return
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(startupDelay):
		}
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		slog.Info("scheduler started", "tick", tickInterval.String())
		for {
			select {
			case <-ctx.Done():
				slog.Info("scheduler stopped")
				return
			case <-ticker.C:
				// 每轮用带超时的子上下文，避免某个任务卡死拖住整个调度器
				runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
				executed := s.Tick(runCtx, time.Now(), batchLimit)
				cancel()
				if executed > 0 {
					slog.Info("scheduled tasks executed", "count", executed)
				}
			}
		}
	}()
}
