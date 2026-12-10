package c

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"deeptalk/apis/middleware"
	"deeptalk/apis/requests"
	"deeptalk/apis/responses"
	"deeptalk/internal/chat"
	"deeptalk/internal/push"

	"github.com/gin-gonic/gin"
)

// ChatController 处理会话、消息与 SSE 流式回答。
type ChatController struct {
	chats *chat.Service // 会话能力
	hub   *streamHub    // SSE 断线续传缓冲
	// push / presence 负责「生成完了但用户不在前台」时的通知；可为 nil
	push     *push.Service
	presence *push.Presence
}

// NewChatController 创建 C 端会话控制器。
func NewChatController(chats *chat.Service, pushSvc *push.Service, presence *push.Presence) *ChatController {
	return &ChatController{chats: chats, hub: newStreamHub(), push: pushSvc, presence: presence}
}

// List 返回当前用户的会话列表，支持标题搜索。
func (h *ChatController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.ConversationListRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "查询参数不合法")
		return
	}
	items, err := h.chats.List(c.Request.Context(), current.ID, req.Keyword)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	out := make([]responses.ConversationResponse, 0, len(items))
	for i := range items {
		out = append(out, responses.NewConversation(&items[i]))
	}
	responses.OK(c, gin.H{"items": out})
}

// Create 新建会话。
func (h *ChatController) Create(c *gin.Context) {
	var req requests.ConversationCreateRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "标题不合法")
		return
	}
	current := middleware.CurrentUser(c)
	conv, err := h.chats.Create(c.Request.Context(), current.ID)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, gin.H{"conversation": responses.NewConversationDetail(conv)})
}

// Get 返回会话详情与全部消息。
func (h *ChatController) Get(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	conv, messages, err := h.chats.Get(c.Request.Context(), current.ID, id)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	out := make([]responses.MessageResponse, 0, len(messages))
	for i := range messages {
		out = append(out, responses.NewMessage(&messages[i]))
	}
	responses.OK(c, gin.H{
		"conversation": responses.NewConversationDetail(conv),
		"messages":     out,
	})
}

// Rename 重命名会话。
// Messages 增量拉取会话消息：带 after_id 时只返回更大的 ID。
// 前端在会话页定时轮询，用于「定时任务跑完后对话里自动出现新消息」。
func (h *ChatController) Messages(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	afterID := uint(0)
	if raw := c.Query("after_id"); raw != "" {
		if parsed, parseErr := strconv.ParseUint(raw, 10, 64); parseErr == nil {
			afterID = uint(parsed)
		}
	}
	_, messages, err := h.chats.MessagesAfter(c.Request.Context(), current.ID, id, afterID)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	out := make([]responses.MessageResponse, 0, len(messages))
	for i := range messages {
		out = append(out, responses.NewMessage(&messages[i]))
	}
	responses.OK(c, gin.H{"messages": out})
}

func (h *ChatController) Rename(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	var req requests.ConversationRenameRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "标题需为 1–60 个字符")
		return
	}
	conv, err := h.chats.Rename(c.Request.Context(), current.ID, id, req.Title)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, gin.H{"conversation": responses.NewConversationDetail(conv)})
}

// Delete 删除会话。
func (h *ChatController) Delete(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	if err := h.chats.Delete(c.Request.Context(), current.ID, id); err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, nil)
}

// BatchDelete 批量删除会话；只删除属于当前用户的。
func (h *ChatController) BatchDelete(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.ConversationBatchDeleteRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "请选择要删除的对话")
		return
	}
	ids := make([]uint, 0, len(req.IDs))
	for _, ref := range req.IDs {
		id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, strconv.FormatUint(uint64(ref), 10))
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	deleted, err := h.chats.DeleteMany(c.Request.Context(), current.ID, ids)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, gin.H{"deleted": len(deleted), "ids": deleted})
}

// clientPlatform 读取客户端声明的平台标识，用于小程序端的内容安全校验。
func clientPlatform(c *gin.Context) string {
	value := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Client")))
	switch value {
	case "mp-weixin", "weixin", "miniprogram", "mp":
		return "mp-weixin"
	case "app":
		return "app"
	default:
		return "web"
	}
}

// Stream 返回 SSE 流：生成过程跑在独立的 goroutine 里，写入 streamHub 缓冲，
// 连接断开不会中断生成；客户端带 resume + last_seq 重连即可补齐漏掉的事件。
func (h *ChatController) Stream(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	var req requests.StreamRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "请求内容不合法")
		return
	}
	key := h.hub.key(current.ID, id)

	// 断线重连：把已有缓冲接上，从 last_seq 之后补发
	if req.Resume {
		if run := h.hub.get(key); run != nil {
			h.attach(c, run, req.LastSeq)
			return
		}
		responses.Fail(c, responses.CodeInvalidArgument, "上一次回答已经结束，请重新发送")
		return
	}

	// 同一会话已有回答在生成：直接拒绝。
	// 不能走到 hub.start——那会把正在输出的那一轮 finish 掉，
	// 第二个请求自己又因 ErrBusy 立刻结束，客户端只会收到一个空响应。
	if run := h.hub.get(key); run != nil && run.active() {
		responses.Fail(c, responses.CodeConflict, "上一条回答还在生成中，请稍候")
		return
	}

	clientIP := strings.TrimSpace(c.GetHeader("X-Real-IP"))
	if clientIP == "" {
		clientIP = middleware.ClientIP(c)
	}
	input := chat.StreamInput{
		Content:       req.Content,
		ModelID:       req.ModelID,
		DeepThinking:  req.DeepThinking,
		WebSearch:     req.WebSearch,
		AttachmentIDs: req.AttachmentIDs,
		Regenerate:    req.Regenerate,
		ClientIP:      clientIP,
		Platform:      clientPlatform(c),
		UIAction:      toUIAction(req.UIAction),
	}

	run := h.hub.start(key)
	ctx, cancel := context.WithCancel(context.Background())
	run.setCancel(cancel)
	go h.generate(ctx, run, key, current.ID, id, input)
	h.attach(c, run, 0)
}

// attach 把一条 SSE 连接挂到正在进行的回答上：先补发积压事件，再实时推送。
func (h *ChatController) attach(c *gin.Context, run *streamRun, afterSeq int) {
	header := c.Writer.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("Connection", "keep-alive")
	// 关闭 Nginx 等反向代理的缓冲，保证逐字输出
	header.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)

	backlog, ch, finished := run.subscribe(afterSeq)
	if ch != nil {
		defer run.unsubscribe(ch)
	}
	write := func(event streamEvent) error {
		if _, err := fmt.Fprintf(c.Writer, "id: %d\nevent: %s\ndata: %s\n\n", event.seq, event.name, event.data); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	}
	for _, event := range backlog {
		if err := write(event); err != nil {
			return
		}
	}
	if finished {
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	clientGone := c.Request.Context().Done()
	for {
		select {
		case <-clientGone:
			// 浏览器断开：生成继续，等它带 last_seq 回来
			return
		case <-ticker.C:
			if _, err := fmt.Fprintf(c.Writer, "event: ping\ndata: {\"ts\":%d}\n\n", time.Now().Unix()); err != nil {
				return
			}
			c.Writer.Flush()
		case event, ok := <-ch:
			if !ok {
				return
			}
			if err := write(event); err != nil {
				return
			}
		}
	}
}

// generate 在独立 context 里跑完一轮（可能包含多次插话），事件写进缓冲。
func (h *ChatController) generate(ctx context.Context, run *streamRun, key string, userID, conversationID uint, input chat.StreamInput) {
	publish := func(event string, payload any) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		run.publish(event, data)
		return nil
	}
	defer func() {
		// 通知要在 finish 之前判断可见性：finish 会把订阅者全部清掉，
		// 之后再问「有没有人在看」永远是没有。
		hidden := h.shouldNotify(run, userID)
		run.finish()
		h.hub.removeAfter(key, run, streamRunTTL)
		if hidden {
			h.notifyDone(ctx, userID, conversationID)
		}
	}()
	// 没有连接监听时也继续生成：跑完会照常落库，用户下次进入会话就能看到完整回答。
	// 上游空闲超时（180s 无数据）与工具轮数上限已经能兜住异常情况。
	for {
		err := h.chats.Stream(ctx, userID, conversationID, input, publish)
		if err != nil {
			// 本轮异常（用户停止 / 上游报错）时，队列里的插话不会再被处理：
			// 取出来并告知前端，避免界面永久停在「排队中」。
			if next, ok, _ := h.chats.PopInterjection(ctx, userID, conversationID); ok && next != nil {
				_ = publish("notice", gin.H{
					"message":      "插话未处理，请重新发送",
					"interjection": next.Content,
				})
			}
			if ctx.Err() != nil {
				_ = publish("error", gin.H{"message": "生成已停止"})
				_ = publish("done", gin.H{"status": "stopped"})
				return
			}
			// 关键：生成前的失败（额度、模型、合规、附件）不推任何事件时，
			// 前端收不到 done 也收不到 error，只会当成断网无限重连。
			// 这里必须把原因明确告诉前端。
			slog.Warn("generation rejected", "conversation_id", conversationID, "error", err)
			_ = publish("error", gin.H{"code": 3001, "message": chat.StreamErrorText(err)})
			_ = publish("done", gin.H{"status": "error"})
			return
		}
		// 生成期间用户可能插了话：当前轮结束后接着处理，不打断连接
		next, ok, popErr := h.chats.PopInterjection(ctx, userID, conversationID)
		if popErr != nil || !ok {
			return
		}
		input = chat.StreamInput{
			Content:      next.Content,
			ModelID:      input.ModelID,
			DeepThinking: input.DeepThinking,
			WebSearch:    input.WebSearch,
			ClientIP:     input.ClientIP,
			Platform:     input.Platform,
			Interjection: true,
		}
	}
}

// StreamState 返回当前会话是否有正在进行的生成。
// 前端进入会话时据此决定要不要等它跑完再刷新消息。
func (h *ChatController) StreamState(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	running, seq := h.hub.state(h.hub.key(current.ID, id))
	responses.OK(c, gin.H{"running": running, "seq": seq})
}

// Stop 取消当前会话正在进行的生成。
// 生成已经不绑定 HTTP 连接，所以「停止生成」必须显式通知服务端，否则会继续烧 token。
func (h *ChatController) Stop(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	run := h.hub.get(h.hub.key(current.ID, id))
	if run != nil {
		run.cancelRun()
	}
	responses.OK(c, gin.H{"stopped": run != nil})
}

// Interject 在生成过程中插入一句话：先入队，等当前轮结束后由同一条流继续处理。
func (h *ChatController) Interject(c *gin.Context) {
	current := middleware.CurrentUser(c)
	id, err := h.chats.ResolveRef(c.Request.Context(), current.ID, c.Param("id"))
	if err != nil {
		responses.FromError(c, err)
		return
	}
	var req requests.InterjectionRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "请求内容不合法")
		return
	}
	item, err := h.chats.QueueInterjection(c.Request.Context(), current.ID, id, req.Content)
	if err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, gin.H{"queued": true, "id": item.ID, "content": item.Content})
}

// Feedback 记录消息赞 / 踩。
func (h *ChatController) Feedback(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var idReq requests.IDRequest
	if err := idReq.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "消息 ID 不合法")
		return
	}
	id := idReq.ID
	var req requests.FeedbackRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "反馈内容不合法")
		return
	}
	if err := h.chats.Feedback(c.Request.Context(), current.ID, id, req.Rating); err != nil {
		responses.FromError(c, err)
		return
	}
	responses.OK(c, nil)
}

// toUIAction 把请求里的卡片动作转成服务层入参。
func toUIAction(action *requests.UIActionRequest) *chat.UIActionInput {
	if action == nil || action.Name == "" {
		return nil
	}
	return &chat.UIActionInput{Name: action.Name, Context: action.Context}
}

// shouldNotify 判断这一轮跑完时要不要发通知。
//
// 以客户端上报的可见性为主：手机切后台后 SSE 连接可能还挂着（服务端仍有订阅者），
// 但用户实际看不到，这正是需要通知的场景。
// 没有订阅者时也算「不在看」，作为可见性上报丢失时的兜底。
func (h *ChatController) shouldNotify(run *streamRun, userID uint) bool {
	if h.push == nil {
		return false
	}
	if h.presence != nil && h.presence.Hidden(userID) {
		return true
	}
	return !run.hasSubscribers()
}

// notifyDone 在对话完成后推送一条通知。
// 失败只记日志：通知是附加能力，不能影响回复本身。
func (h *ChatController) notifyDone(ctx context.Context, userID, conversationID uint) {
	if h.push == nil {
		return
	}
	conv, err := h.chats.FindConversation(ctx, userID, conversationID)
	if err != nil {
		return
	}
	// 取这条会话最后一条助手消息，用它的开头做通知正文
	title := strings.TrimSpace(conv.Title)
	if title == "" {
		title = "小橘"
	}
	body := "回答已完成"
	if last, msgErr := h.chats.LatestAssistantMessage(ctx, userID, conversationID); msgErr == nil && last != nil {
		if text := collapseSpace(last.Content); text != "" {
			body = truncateRunes(text, 60)
		}
	}
	h.push.Notify(ctx, userID, push.Payload{
		Title: title,
		Body:  body,
		URL:   "/chat/" + conv.PublicID,
		Tag:   "conv-" + conv.PublicID,
		Icon:  "/icons/icon-192.png",
	})
}

// collapseSpace 把正文压成一行：通知里换行会变成空格，先处理省得难看。
func collapseSpace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// truncateRunes 按字符截断。
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
