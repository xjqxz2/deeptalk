package c

// 「小橘对你的了解」接口：查看、纠正、删除，以及两个开关。
//
// 记忆必须**完全可见可改**：它是自动推断出来的，可能记错；
// 用户看不到就无法纠正，时间一长会一直按错的认知回答。
//
// 本文件只做四件事：绑定参数、格式校验、调 internal、写响应。
// 不写业务判断，也不拼匿名响应结构。

import (
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"

	"deeptalk/apis/middleware"
	"deeptalk/apis/requests"
	"deeptalk/apis/responses"
	"deeptalk/internal/memory"
)

// MemoryController 提供长期记忆的读写。
type MemoryController struct {
	memories *memory.Service // 长期记忆服务；nil 表示功能未装配
}

// NewMemoryController 创建记忆控制器。
func NewMemoryController(svc *memory.Service) *MemoryController {
	return &MemoryController{memories: svc}
}

// List 返回当前用户的全部记忆与两个开关状态。
//
// 记忆服务未装配时返回空列表而不是报错：这是可选能力，
// 不该让用户看到一屏红色错误。
func (h *MemoryController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.memories == nil {
		responses.OK(c, responses.NewMemoryListResponse(nil, nil))
		return
	}

	items, err := h.memories.List(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取失败")
		return
	}

	// 读不到开关状态时按「关闭」返回，并附带 message：
	// 编造一个「已开启」会让用户以为记忆正在生效，而实际可能根本没读到配置。
	profile, profileErr := h.memories.Profile(c.Request.Context(), current.ID)
	out := responses.NewMemoryListResponse(items, profile)
	if profileErr != nil || profile == nil {
		out = responses.NewMemoryListResponse(nil, nil)
		out.Message = "记忆状态读取失败，请稍后重试"
	}
	responses.OK(c, out)
}

// State 只返回两个开关状态。
//
// 输入框上的灯泡按钮用它，避免为了一个按钮把整份记忆拉下来。
func (h *MemoryController) State(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}
	if h.memories == nil {
		responses.OK(c, responses.NewMemoryStateResponse(nil))
		return
	}
	profile, err := h.memories.Profile(c.Request.Context(), current.ID)
	if err != nil {
		// 与 List 同口径：读不到就按关闭返回，不编造「已开启」
		responses.OK(c, responses.NewMemoryStateResponse(nil))
		return
	}
	responses.OK(c, responses.NewMemoryStateResponse(profile))
}

// Update 修正一条记忆。
//
// 改过的记忆会被业务层标为固定，之后自动淘汰不会删除它。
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

	var req requests.UpdateMemoryRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "内容为空或过长")
		return
	}

	// 把业务错误映射成可读提示：直接回「修改失败」会让人不知道是太长还是已被删。
	switch err := h.memories.Update(c.Request.Context(), current.ID, uint(id), req.Text, req.Kind); {
	case err == nil:
	case errors.Is(err, memory.ErrEmpty):
		responses.Fail(c, responses.CodeInvalidArgument, "内容不能为空")
		return
	case errors.Is(err, memory.ErrTooLong):
		responses.Fail(c, responses.CodeInvalidArgument, "内容过长，请精简后再保存")
		return
	case errors.Is(err, memory.ErrNotFound):
		responses.Fail(c, responses.CodeInvalidArgument, "这条记忆已不存在")
		return
	default:
		responses.Fail(c, responses.CodeInternal, "修改失败")
		return
	}
	responses.OK(c, responses.NewOK())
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
	responses.OK(c, responses.NewOK())
}

// Settings 开关自动学习与对话注入。
//
// 两个开关互相独立：关掉学习仍可注入已有记忆，反之亦然。
func (h *MemoryController) Settings(c *gin.Context) {
	current := middleware.CurrentUser(c)
	if current == nil {
		responses.Fail(c, responses.CodeUnauthenticated, "请先登录")
		return
	}

	var req requests.UpdateMemorySettingsRequest
	if err := req.Bind(c); err != nil {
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

	// 回读一次状态，保证前端拿到的就是落库后的真实值
	profile, err := h.memories.Profile(c.Request.Context(), current.ID)
	if err != nil {
		responses.OK(c, responses.NewMemoryStateResponse(nil))
		return
	}
	responses.OK(c, responses.NewMemoryStateResponse(profile))
}
