package schedule

import (
	"context"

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
