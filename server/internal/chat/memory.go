package chat

// 长期记忆的异步整理（「小橘越来越懂你」的实现）。
//
// 为什么异步：整理要额外跑一次模型，放在回复链路上会让每条消息都变慢。
// 为什么要限流：一次整理 = 一次模型调用，用户聊得勤的时候不能每条都整理。
// 为什么只记「结论」而不是整段对话：原始对话会迅速撑爆上下文，也会把隐私原样留存。

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"deeptalk/internal/memory"
	"deeptalk/internal/provider"
)

// 整理参数。
const (
	memoryCooldown    = 10 * time.Minute // 同一用户两次整理的最小间隔
	memoryBatch       = 4                // 一轮最多整理几个用户，避免抢占正常请求
	memoryScanPeriod  = 2 * time.Minute  // 扫描间隔
	memoryContextMsgs = 30               // 每次最多看最近多少条消息
	memoryTimeout     = 60 * time.Second
)

// memoryPrompt 是整理记忆的系统提示。
//
// 要求输出严格 JSON 数组，是因为后面要结构化落库；让模型直接改写成一段话，
// 用户就没法逐条删改了。
const memoryPrompt = `你在维护一份「关于这位用户」的长期记忆。请从对话里提炼值得长期记住的信息。

只记这七类，其余一律丢弃：
- style：**该怎么跟他说话**——语气、回复长度、要不要客套、是否直接、用不用表情、
  称呼方式、喜欢被追问还是喜欢自己拿主意。这类最重要，它决定你的表达方式。
- profile：身份、职业、所在城市、长期背景
- project：正在做的事、项目、目标、进行中的计划
- routine：稳定的习惯与日常安排
- preference：明确的偏好与口味（喜欢/讨厌什么、习惯怎样工作）
- relation：他身边的人，只记称呼与关系（例如「女儿读小学」），不要记姓名以外的隐私
- other：确实值得记但归不进上类的

关于 style 的特别要求（这是揣测，必须严格）：
- **只写有证据的**：他明确说过（「别废话」「简单点」）、或反复表现出同一倾向（连续几次都追问细节、
  或都只回两个字）。只出现一次的信号不算，宁可这条不写。
- 写成**可执行的指令**，不要写形容词堆砌。
  好例子：「回答直接给结论，不要开场客套」「他常用短句，回复控制在三句内」
  坏例子：「他是个理性的人」「性格内向」
- 不要判断人格、心理状态、价值观、政治倾向、健康与私生活。
- 与已有 style 矛盾时（他最近明显改变了习惯），输出新的那条，让它取代旧的。

严格不要记：
- 一次性的事实、临时信息、闲聊寒暄
- 密码、密钥、证件号、银行卡、手机号等凭据与敏感标识
- 对话里的具体提问内容、你给过的回答
- 你没把握的猜测、以及任何涉及人格评判的结论

输出要求：只输出一个 JSON 数组，不要任何解释、不要代码围栏。
每项形如 {"kind":"style","text":"..."}，text 用第三人称、一句话、40 字以内。
如果没有值得新增的内容，输出 []。
已经存在的记忆不要重复输出。`

// memoryResult 是模型返回的数组元素。
type memoryResult struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// MemoryLoop 周期性地把「有新对话」的用户整理一遍。
//
// 用 dirty 标记 + 冷却时间实现限流：用户聊得再勤，一个用户也最多每 10 分钟整理一次。
func (s *Service) MemoryLoop(ctx context.Context) {
	if s.memory == nil {
		return
	}
	ticker := time.NewTicker(memoryScanPeriod)
	defer ticker.Stop()
	// 启动后先等一会，别和冷启动抢资源
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Minute):
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.distillPending(ctx)
		}
	}
}

// distillPending 处理一批待整理用户。
func (s *Service) distillPending(ctx context.Context) {
	// ticker 周期可能短于一批的处理耗时，防重入免得同一批被反复扫
	if !memoryState.TryLock() {
		return
	}
	defer memoryState.Unlock()
	users, err := s.memory.PendingUsers(ctx, memoryCooldown, memoryBatch)
	if err != nil || len(users) == 0 {
		return
	}
	for i := range users {
		if ctx.Err() != nil {
			return
		}
		s.distillUser(ctx, users[i].UserID)
	}
}

// distillUser 整理单个用户的记忆。
func (s *Service) distillUser(ctx context.Context, userID uint) {
	// 每个用户单独超时，避免一个卡住拖垮整批
	runCtx, cancel := context.WithTimeout(ctx, memoryTimeout)
	defer cancel()

	if err := s.distill(runCtx, userID); err != nil {
		s.memory.FinishRun(runCtx, userID, err.Error())
		slog.Warn("memory: 整理失败", "user_id", userID, "error", err)
		return
	}
	s.memory.FinishRun(runCtx, userID, "")
}

// distill 真正做一次整理。
func (s *Service) distill(ctx context.Context, userID uint) error {
	transcript, conversationID, err := s.recentTranscript(ctx, userID, memoryContextMsgs)
	if err != nil {
		return err
	}
	if strings.TrimSpace(transcript) == "" {
		return nil
	}
	existing, err := s.memory.List(ctx, userID)
	if err != nil {
		return err
	}
	var known strings.Builder
	for _, item := range existing {
		known.WriteString("- ")
		known.WriteString(item.Kind)
		known.WriteString("：")
		known.WriteString(item.Text)
		known.WriteString("\n")
	}
	user := "已知记忆：\n"
	if known.Len() == 0 {
		user += "（还没有）\n"
	} else {
		user += known.String()
	}
	user += "\n最近的对话：\n" + transcript
	user += "\n\n请输出需要新增的记忆 JSON 数组。"

	model, prov, err := s.providers.DefaultModel(ctx)
	if err != nil {
		return err
	}
	var out strings.Builder
	_, err = s.providers.StreamCompletion(ctx, prov, model.ModelID, []provider.ChatMessage{
		{Role: "system", Content: memoryPrompt},
		{Role: "user", Content: user},
	}, false, "", 1200, memoryTimeout, func(ev provider.StreamEvent) error {
		if ev.Kind == "content" {
			out.WriteString(ev.Delta)
		}
		return nil
	})
	if err != nil {
		return err
	}
	items := parseMemoryJSON(out.String())
	if len(items) == 0 {
		return nil
	}
	added, err := s.memory.Apply(ctx, userID, conversationID, items)
	if err != nil {
		return err
	}
	if added > 0 {
		slog.Info("memory: 已更新", "user_id", userID, "added", added)
	}
	return nil
}

// recentTranscript 把用户最近的对话拼成一段纯文本。
//
// 只取 user 与 assistant 的正文，跳过思考链与工具结果：
// 记忆要的是「聊了什么」，不是内部的执行细节。
func (s *Service) recentTranscript(ctx context.Context, userID uint, limit int) (string, uint, error) {
	// 最近 5 个会话
	var convs []Conversation
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).
		Order("updated_at DESC").Limit(5).Find(&convs).Error; err != nil {
		return "", 0, err
	}
	if len(convs) == 0 {
		return "", 0, nil
	}
	ids := make([]uint, 0, len(convs))
	for i := range convs {
		ids = append(ids, convs[i].ID)
	}
	lastConversationID := ids[0]
	var messages []Message
	if err := s.db.WithContext(ctx).
		Where("conversation_id IN ? AND role IN ?", ids, []string{RoleUser, RoleAssistant}).
		Order("id DESC").Limit(limit).Find(&messages).Error; err != nil {
		return "", 0, err
	}
	var builder strings.Builder
	// 查询是倒序，输出要正序
	for i := len(messages) - 1; i >= 0; i-- {
		text := strings.TrimSpace(messages[i].Content)
		if text == "" {
			continue
		}
		if len([]rune(text)) > 400 {
			text = string([]rune(text)[:400])
		}
		if messages[i].Role == RoleUser {
			builder.WriteString("用户：")
		} else {
			builder.WriteString("小橘：")
		}
		builder.WriteString(text)
		builder.WriteString("\n")
	}
	return builder.String(), lastConversationID, nil
}

// parseMemoryJSON 从模型输出里抠出 JSON 数组。
//
// 模型经常包一层 ```json 或加解释，所以不能直接 Unmarshal 整段：
// 截取第一个 [ 到最后一个 ] 再解析。解析失败就当没有新增。
func parseMemoryJSON(raw string) []memory.Additions {
	text := strings.TrimSpace(raw)
	if start := strings.Index(text, "["); start >= 0 {
		if end := strings.LastIndex(text, "]"); end > start {
			text = text[start : end+1]
		}
	}
	var parsed []memoryResult
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil
	}
	out := make([]memory.Additions, 0, len(parsed))
	for _, item := range parsed {
		text := strings.TrimSpace(item.Text)
		if text == "" {
			continue
		}
		out = append(out, memory.Additions{Kind: item.Kind, Text: text})
	}
	return out
}

// memoryMu 保证同一轮扫描不会重入（ticker 周期可能短于批量处理耗时）。
type memoryGuard struct {
	mu sync.Mutex
}

var memoryState = &memoryGuard{}

// TryLock 供 distillPending 防重入。
func (g *memoryGuard) TryLock() bool {
	if g.mu.TryLock() {
		return true
	}
	return false
}

// Unlock 释放。
func (g *memoryGuard) Unlock() { g.mu.Unlock() }
