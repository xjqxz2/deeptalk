package schedule

import (
	"context"
	"fmt"
	"strings"

	"deeptalk/internal/chat"
	"deeptalk/internal/user"
)

// ChatBridge 把 schedule.Service 接到 chat 的两个能力上：
// 一是把模型创建任务的请求落成任务记录，二是让任务能真正跑一轮。
// 单独放在本文件，避免 schedule 与 chat 互相 import 造成环：
// chat 只依赖本包声明的接口，本包依赖 chat 的具体实现。
type ChatBridge struct {
	// users 用于读取套餐，判断配额
	users *user.Service
	// tasks 是本包的 Service
	tasks *Service
}

// NewChatBridge 创建桥接对象。
func NewChatBridge(tasks *Service, users *user.Service) *ChatBridge {
	return &ChatBridge{tasks: tasks, users: users}
}

// ConversationSummary 汇总该会话任务的执行情况，注入到模型上下文里。
// 返回空串表示这个会话没有任务，不占提示词。
func (b *ChatBridge) ConversationSummary(ctx context.Context, userID, conversationID uint) string {
	tasks, err := b.tasks.TasksOfConversation(ctx, userID, conversationID)
	if err != nil || len(tasks) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("【本会话的定时任务】")
	for i := range tasks {
		task := &tasks[i]
		builder.WriteString("\n- ")
		builder.WriteString(task.Name)
		builder.WriteString("：")
		if task.Status == StatusActive {
			builder.WriteString("运行中，每 ")
			builder.WriteString(formatInterval(task.IntervalSeconds))
			builder.WriteString(" 一次")
		} else {
			builder.WriteString("已终止（")
			builder.WriteString(reasonText(task.TerminatedReason))
			builder.WriteString("）")
		}
		builder.WriteString(fmt.Sprintf("，已执行 %d 次", task.RunCount))
		if task.LastRunAt != nil {
			builder.WriteString("，最近一次 ")
			builder.WriteString(task.LastRunAt.Format("01-02 15:04"))
		}
		if task.RunCount == 0 {
			builder.WriteString("，还没有执行过")
		} else if strings.TrimSpace(task.LastResult) != "" {
			builder.WriteString("，最近结果：")
			builder.WriteString(truncate(task.LastResult, 120))
		}
		builder.WriteString("；完成条件：")
		builder.WriteString(truncate(task.Condition, 60))
	}
	builder.WriteString("\n每轮执行完，结果会自动追加到本会话，你可以直接引用。")
	return builder.String()
}

// reasonText 把终止原因翻译成中文。
func reasonText(reason string) string {
	switch reason {
	case ReasonConditionMet:
		return "完成条件已满足"
	case ReasonMaxRuns:
		return "已达最大次数"
	case ReasonManual:
		return "用户手动停止"
	default:
		return "已结束"
	}
}

// formatInterval 把秒数格式化成可读间隔。
func formatInterval(seconds int) string {
	switch {
	case seconds%3600 == 0 && seconds >= 3600:
		return fmt.Sprintf("%d 小时", seconds/3600)
	case seconds%60 == 0:
		return fmt.Sprintf("%d 分钟", seconds/60)
	default:
		return fmt.Sprintf("%d 秒", seconds)
	}
}

// CreateFromTool 实现 chat.ScheduleStore。
func (b *ChatBridge) CreateFromTool(ctx context.Context, userID, conversationID uint, in chat.ScheduleToolInput) (uint, string, int, error) {
	current, err := b.users.ByID(ctx, userID)
	if err != nil {
		return 0, "", 0, err
	}
	task, err := b.tasks.Create(ctx, current, CreateInput{
		Name:            in.Name,
		Prompt:          in.Prompt,
		IntervalSeconds: in.IntervalSeconds,
		Condition:       in.Condition,
		MaxRuns:         in.MaxRuns,
		ConversationID:  conversationID,
	})
	if err != nil {
		return 0, "", 0, err
	}
	return task.ID, task.Name, task.IntervalSeconds, nil
}
