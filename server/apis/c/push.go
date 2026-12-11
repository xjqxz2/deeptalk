package c

// 通知（Web Push）相关接口：订阅、退订、可见性上报。
//
// 为什么订阅要放在服务端：iOS 16.4+ 的 PWA 只支持标准 Web Push，
// 通知必须由推送服务唤起 Service Worker 显示；页面被挂起后前端代码跑不了，
// 「生成完了在本地弹通知」在 iOS 上根本不会执行。

import (
	"github.com/gin-gonic/gin"
	"strings"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/push"
)

// PushController 提供推送配置与订阅管理。
type PushController struct {
	push     *push.Service
	presence *push.Presence
}

// NewPushController 创建推送控制器。
func NewPushController(svc *push.Service, presence *push.Presence) *PushController {
	return &PushController{push: svc, presence: presence}
}

// Config 返回前端订阅所需的 VAPID 公钥与是否可用。
//
// 始终返回 200：通知是可选能力，未配置时 enabled=false 让前端隐藏入口，
// 不要让客户端看到一屏报错。
func (h *PushController) Config(c *gin.Context) {
	if h.push == nil {
		responses.OK(c, responses.NewPushConfigResponse(false, "", nil))
		return
	}
	key, err := h.push.PublicKey(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		responses.OK(c, responses.NewPushConfigResponse(false, "", nil))
		return
	}
	current := middleware.CurrentUser(c)
	subscribed := false
	if current != nil {
		subscribed, _ = h.push.Subscribed(c.Request.Context(), current.ID)
	}
	responses.OK(c, responses.NewPushConfigResponse(true, key, &subscribed))
}

// subscribeRequest 是浏览器订阅对象的投影。
type subscribeRequest struct {
	Endpoint string `json:"endpoint" binding:"required"`
	P256DH   string `json:"p256dh" binding:"required"`
	Auth     string `json:"auth" binding:"required"`
}

// Subscribe 保存一条推送订阅。
func (h *PushController) Subscribe(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.push == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "通知功能未启用")
		return
	}
	var req subscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "订阅参数不完整")
		return
	}
	if err := h.push.Subscribe(c.Request.Context(), current.ID, req.Endpoint, req.P256DH, req.Auth, c.Request.UserAgent()); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "订阅失败，请重试")
		return
	}
	responses.OK(c, responses.NewPushSubscriptionResponse(true))
}

// Unsubscribe 删除订阅。
//
// 端点走查询参数而不是请求体：DELETE 在共享请求封装里不带 body，
// 而查询串同样参与签名，安全口径不变。
func (h *PushController) Unsubscribe(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.push == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "通知功能未启用")
		return
	}
	endpoint := strings.TrimSpace(c.Query("endpoint"))
	if endpoint == "" {
		responses.Fail(c, responses.CodeInvalidArgument, "缺少订阅端点")
		return
	}
	if err := h.push.Unsubscribe(c.Request.Context(), current.ID, endpoint); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "退订失败")
		return
	}
	responses.OK(c, responses.NewPushSubscriptionResponse(false))
}

// presenceRequest 是可见性上报。
type presenceRequest struct {
	Hidden bool `json:"hidden"`
}

// Presence 记录用户当前是否在后台（前端在 visibilitychange 时上报）。
//
// 一直返回 200 且不回数据：前端用 sendBeacon 发，拿不到响应。
func (h *PushController) Presence(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.OK(c, responses.NewOK())
		return
	}
	var req presenceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.OK(c, responses.NewOK())
		return
	}
	if h.presence != nil {
		h.presence.SetHidden(current.ID, req.Hidden)
	}
	responses.OK(c, responses.NewOK())
}
