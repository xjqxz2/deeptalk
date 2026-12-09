package c

import (
	"context"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/deepapps"

	"github.com/gin-gonic/gin"
)

// AppLister 是应用容器管理器（deepapps）的只读能力。
// 定义在消费方：控制器只关心「能不能列出应用」，不关心它背后是 MCP 还是别的东西。
type AppLister interface {
	CallTool(ctx context.Context, userID uint, name string, args any) (string, error)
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

	out, err := h.apps.CallTool(c.Request.Context(), current.ID, "app_list", map[string]any{})
	if err != nil {
		_ = c.Error(err)
		responses.OK(c, gin.H{"items": []deepapps.AppSummary{}, "enabled": false, "message": "应用管理器暂不可用"})
		return
	}

	items, parseErr := deepapps.ParseAppList(out)
	if parseErr != nil {
		_ = c.Error(parseErr)
		responses.OK(c, gin.H{"items": []deepapps.AppSummary{}, "enabled": true, "message": "应用列表格式无法识别"})
		return
	}
	responses.OK(c, gin.H{"items": items, "enabled": true})
}
