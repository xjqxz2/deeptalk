package chat

import (
	"context"
	"errors"
	"strings"
	"time"

	"deeptalk/internal/provider"
)

// EnsureConversation 为定时任务创建一个专用会话。
func (s *Service) EnsureConversation(ctx context.Context, userID uint, title string) (uint, error) {
	conv, err := s.Create(ctx, userID)
	if err != nil {
		return 0, err
	}
	// 给会话起个能认出来的标题，方便在侧栏里找到它
	if trimmed := strings.TrimSpace(title); trimmed != "" {
		_, _ = s.Rename(ctx, userID, conv.ID, truncateRunesForJudge(trimmed, 40))
	}
	return conv.ID, nil
}

// RunTask 在指定会话里执行一段定时任务指令，返回本轮正文。
// 复用正常的流式生成：把 delta 收集起来，其余事件（思考、工具、用量）忽略，
// 因为这些内容不会展示给用户，只是任务的执行过程。
func (s *Service) RunTask(ctx context.Context, userID, conversationID uint, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("task prompt is empty")
	}
	var builder strings.Builder
	emit := func(event string, payload any) error {
		if event != "delta" {
			return nil
		}
		if payloadValue, ok := payload.(DeltaPayload); ok {
			builder.WriteString(payloadValue.Delta)
		}
		return nil
	}
	err := s.Stream(ctx, userID, conversationID, StreamInput{
		Content:  prompt,
		Platform: "task",
	}, emit)
	if err != nil {
		return "", err
	}
	return builder.String(), nil
}

// DeliverResult 把一次任务执行的结果作为助手消息追加到原会话。
// 不建立「用户提问 + 助手回答」的两条消息，只写一条带标识的助手消息：
// 任务结果属于系统播报，不需要伪装成用户的问题。
func (s *Service) DeliverResult(ctx context.Context, userID, conversationID uint, taskName, result string, met bool, reason string) error {
	conv, err := s.findConversation(ctx, userID, conversationID)
	if err != nil {
		return err
	}
	// 标题里点明来源与结果状态，前端据 task_marker 渲染徽标
	marker := "定时任务:" + taskName
	switch reason {
	case "condition_met":
		marker += "（已完成，任务结束）"
	case "max_runs":
		marker += "（已达最大次数，任务结束）"
	}
	body := strings.TrimSpace(result)
	if body == "" {
		body = "本轮没有产出内容。"
	}
	message := &Message{
		UserID:         userID,
		ConversationID: conv.ID,
		Role:           RoleAssistant,
		Content:        body,
		Status:         StatusComplete,
		ModelName:      "定时任务",
		TaskMarker:     marker,
	}
	if err := dalCreateMessage(ctx, s.db, message); err != nil {
		return err
	}
	// 让会话在侧栏里冒到最前，用户一眼能看到有新结果
	now := time.Now()
	return dalUpdateConversation(ctx, s.db, conv.ID, ConversationUpdate{UpdatedAt: &now})
}

// JudgeCondition 让模型判断完成条件是否已满足。
// 只接受「是 / 否」两种回答；解析不出来时按「未完成」处理，
// 避免因为模型输出不确定就把任务误终止。
func (s *Service) JudgeCondition(ctx context.Context, userID uint, condition, result string) (bool, error) {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return false, errors.New("condition is empty")
	}
	judgePrompt := "你是任务完成判定器。根据「完成条件」和「本轮结果」判断条件是否已经满足。\n" +
		"只输出一个字：满足输出「是」，不满足输出「否」。不要解释。\n\n" +
		"完成条件：" + condition + "\n\n" +
		"本轮结果：\n" + truncateRunesForJudge(result, 1500)

	var builder strings.Builder
	emit := func(event string, payload any) error {
		if event != "delta" {
			return nil
		}
		if payloadValue, ok := payload.(DeltaPayload); ok {
			builder.WriteString(payloadValue.Delta)
		}
		return nil
	}
	// 判定用一次性问答：不落库、不建会话，直接走上游纯文本生成。
	answer, err := s.completeOnce(ctx, judgePrompt, emit)
	if err != nil {
		return false, err
	}
	text := strings.TrimSpace(answer)
	return strings.HasPrefix(text, "是") || strings.HasPrefix(strings.ToLower(text), "yes"), nil
}

// truncateRunesForJudge 截断判定输入，避免超长结果把判定提示撑爆。
func truncateRunesForJudge(text string, max int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}

// completeOnce 做一次「不落库」的单轮生成，用于任务完成条件判定这类内部调用。
// 不创建会话、不写消息，避免污染用户的会话列表。
func (s *Service) completeOnce(ctx context.Context, prompt string, emit Emitter) (string, error) {
	routing := s.providers.Routing(ctx)
	if routing.DefaultModelID == 0 {
		return "", errors.New("no default model configured")
	}
	model, prov, err := s.providers.ResolveModel(ctx, routing.DefaultModelID)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, err = s.providers.StreamCompletion(callCtx, prov, model.ModelID, []provider.ChatMessage{
		{Role: "user", Content: prompt},
	}, false, "", 64, 30*time.Second, func(ev provider.StreamEvent) error {
		if ev.Kind != "content" {
			return nil
		}
		builder.WriteString(ev.Delta)
		// 判定只要一个字，拿到首个非空片段就可以收手
		if strings.TrimSpace(builder.String()) != "" {
			return errEnough
		}
		return nil
	})
	if err != nil && !errors.Is(err, errEnough) {
		return "", err
	}
	out := strings.TrimSpace(builder.String())
	if emit != nil {
		_ = emit("delta", DeltaPayload{Delta: out})
	}
	return out, nil
}

// errEnough 用于提前结束一次性生成的流式读取。
var errEnough = errors.New("enough")
