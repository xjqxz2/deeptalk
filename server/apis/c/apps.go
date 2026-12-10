package c

import (
	"context"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/deepapps"

	"github.com/gin-gonic/gin"
)

// AppLister 是应用容器管理器（deepapps）暴露给控制器的能力。
// 定义在消费方：控制器只关心这些动作，不关心它背后是 MCP 还是别的东西。
type AppLister interface {
	CallTool(ctx context.Context, userID uint, name string, args any) (string, error)
	ListApps(ctx context.Context, userID uint) ([]deepapps.AppSummary, error)
	RenameApp(ctx context.Context, userID uint, appID string, name string) error
	DeleteApp(ctx context.Context, userID uint, appID string) error
	StopApp(ctx context.Context, userID uint, appID string) error
	StartApp(ctx context.Context, userID uint, appID string) error
}

// AppsController 返回当前用户的应用列表。
// 数据来自 deepapps 的 app_list 工具，deeptalk 不落库、只做投影：
// 容器是否真的在跑，以 deepapps 为准。
type AppsController struct {
	apps AppLister
}

// NewAppsController 创建控制器；apps 为 nil 表示应用能力未启用。
func NewAppsController(apps AppLister) *AppsController {
	return &AppsController{apps: apps}
}

// List 返回应用列表。
// 管理器不可用或返回格式不认识时，**不报错**，而是返回空列表 + enabled/message：
// 面板是可选功能，管理器挂了不应该让用户看到一屏红色错误。
func (h *AppsController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if h.apps == nil {
		responses.OK(c, gin.H{"items": []deepapps.AppSummary{}, "enabled": false, "message": "应用管理器未启用"})
		return
	}

	items, err := h.apps.ListApps(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.OK(c, gin.H{"items": []deepapps.AppSummary{}, "enabled": false, "message": "应用管理器暂不可用"})
		return
	}
	responses.OK(c, gin.H{"items": items, "enabled": true})
}

// renameRequest 是改名入参。
type renameRequest struct {
	Name string `json:"name" binding:"max=64"` // 新的显示名；空串表示恢复原名
}

// Rename 设置应用在小橘里显示的名字。
// deepapps 没有改名能力，这里改的是小橘侧的别名（只影响面板里显示的名字）。
func (h *AppsController) Rename(c *gin.Context) {
	if h.apps == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "应用管理器未启用")
		return
	}
	var req renameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	current := middleware.CurrentUser(c)
	if err := h.apps.RenameApp(c.Request.Context(), current.ID, c.Param("id"), req.Name); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "改名失败：应用不存在或无权操作")
		return
	}
	responses.OK(c, gin.H{"app_id": c.Param("id"), "name": req.Name})
}

// Delete 删除应用（容器 + 数据卷 + 镜像 + 源码），不可恢复。
// 前端必须二次确认后再调；服务端这边固定带 confirm=true 交给 deepapps。
func (h *AppsController) Delete(c *gin.Context) {
	if h.apps == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "应用管理器未启用")
		return
	}
	current := middleware.CurrentUser(c)
	appID := c.Param("id")
	if err := h.apps.DeleteApp(c.Request.Context(), current.ID, appID); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "删除失败：应用不存在或无权操作")
		return
	}
	responses.OK(c, gin.H{"app_id": appID, "deleted": true})
}

// Stop 停止应用。
func (h *AppsController) Stop(c *gin.Context) {
	if h.apps == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "应用管理器未启用")
		return
	}
	current := middleware.CurrentUser(c)
	if err := h.apps.StopApp(c.Request.Context(), current.ID, c.Param("id")); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "停止失败：应用不存在或无权操作")
		return
	}
	responses.OK(c, gin.H{"app_id": c.Param("id"), "stopped": true})
}

// Start 启动应用。
func (h *AppsController) Start(c *gin.Context) {
	if h.apps == nil {
		responses.Fail(c, responses.CodeInvalidArgument, "应用管理器未启用")
		return
	}
	current := middleware.CurrentUser(c)
	if err := h.apps.StartApp(c.Request.Context(), current.ID, c.Param("id")); err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInvalidArgument, "启动失败：应用不存在或无权操作")
		return
	}
	responses.OK(c, gin.H{"app_id": c.Param("id"), "started": true})
}
