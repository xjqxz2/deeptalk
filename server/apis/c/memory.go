package c

// 「小橘对你的了解」接口：查看、纠正、删除，以及自动学习的开关。
//
// 记忆必须**完全可见可改**：它是自动推断出来的，可能记错；
// 用户看不到就无法纠正，时间一长会一直按错的认知回答。

import (
	"github.com/gin-gonic/gin"
	"strconv"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/memory"
)

// MemoryController 提供长期记忆的读写。
type MemoryController struct {
	memories *memory.Service
}

// NewMemoryController 创建记忆控制器。
func NewMemoryController(svc *memory.Service) *MemoryController {
	return &MemoryController{memories: svc}
}

// List 返回当前用户的全部记忆与开关状态。
func (h *MemoryController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.memories == nil {
		responses.OK(c, gin.H{"items": []memory.Memory{}, "enabled": false, "inject": false})
		return
	}
	items, err := h.memories.List(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取失败")
		return
	}
	profile, err := h.memories.Profile(c.Request.Context(), current.ID)
	if err != nil {
		profile = &memory.Profile{Enabled: true}
	}
	responses.OK(c, gin.H{
		"items":      items,
		"enabled":    profile.Enabled,
		"inject":     profile.Inject,
		"last_run":   profile.LastRun,
		"last_error": profile.LastError,
	})
}

// State 只返回开关状态。
//
// 输入框上的记忆按钮只需要两个布尔值，没必要把整份记忆拉下来。
func (h *MemoryController) State(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.memories == nil {
		responses.OK(c, gin.H{"enabled": false, "inject": false})
		return
	}
	profile, err := h.memories.Profile(c.Request.Context(), current.ID)
	if err != nil || profile == nil {
		responses.OK(c, gin.H{"enabled": true, "inject": true})
		return
	}
	responses.OK(c, gin.H{"enabled": profile.Enabled, "inject": profile.Inject})
}

// updateMemoryRequest 修改一条记忆。
type updateMemoryRequest struct {
	Text string `json:"text" binding:"required,max=400"`
	Kind string `json:"kind"`
}

// Update 修正一条记忆。改过的记忆会被标为固定，自动淘汰时不动它。
func (h *MemoryController) Update(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "记忆 ID 不合法")
		return
	}
	var req updateMemoryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "内容为空或过长")
		return
	}
	if err := h.memories.Update(c.Request.Context(), current.ID, uint(id), req.Text, req.Kind); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "修改失败")
		return
	}
	responses.OK(c, gin.H{"ok": true})
}

// Delete 删除一条记忆。
func (h *MemoryController) Delete(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "记忆 ID 不合法")
		return
	}
	if err := h.memories.Delete(c.Request.Context(), current.ID, uint(id)); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "删除失败")
		return
	}
	responses.OK(c, gin.H{"ok": true})
}

// settingsRequest 开关。
//
// 用指针区分「没传」与「传了 false」：两个开关各自独立，
// 一次调用只想改其中一个时不能把另一个冲掉。
type settingsRequest struct {
	Enabled *bool `json:"enabled"`
	Inject  *bool `json:"inject"`
}

// Settings 开关自动学习。关闭后不再整理新记忆，已有记忆也不再注入。
func (h *MemoryController) Settings(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	var req settingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	if req.Enabled != nil {
		if err := h.memories.SetEnabled(c.Request.Context(), current.ID, *req.Enabled); err != nil {
			responses.Fail(c, responses.CodeInternal, "保存失败")
			return
		}
	}
	if req.Inject != nil {
		if err := h.memories.SetInject(c.Request.Context(), current.ID, *req.Inject); err != nil {
			responses.Fail(c, responses.CodeInternal, "保存失败")
			return
		}
	}
	profile, _ := h.memories.Profile(c.Request.Context(), current.ID)
	out := gin.H{"ok": true}
	if profile != nil {
		out["enabled"] = profile.Enabled
		out["inject"] = profile.Inject
	}
	responses.OK(c, out)
}
