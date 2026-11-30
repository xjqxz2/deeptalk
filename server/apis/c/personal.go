package c

import (
	"errors"
	"io"

	"deeptalk/apis/middleware"
	"deeptalk/apis/requests"
	"deeptalk/apis/responses"
	"deeptalk/internal/personal"

	"github.com/gin-gonic/gin"
)

// PersonalController 管理用户自己的 MCP 服务器与 Skill。
// 所有方法都只用当前登录用户，不接受外部传入的 user id。
type PersonalController struct {
	items *personal.Service
}

// NewPersonalController 创建控制器。
func NewPersonalController(items *personal.Service) *PersonalController {
	return &PersonalController{items: items}
}

// Quota 返回当前用户的配额。
func (h *PersonalController) Quota(c *gin.Context) {
	current := middleware.CurrentUser(c)
	quota, err := h.items.QuotaOf(c.Request.Context(), current)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取配额失败")
		return
	}
	responses.OK(c, responses.QuotaResponse{
		MCPUsed:    quota.MCPUsed,
		MCPLimit:   quota.MCPLimit,
		SkillUsed:  quota.SkillUsed,
		SkillLimit: quota.SkillLimit,
		Plan:       quota.Plan,
	})
}

// ListMCP 返回当前用户的 MCP 服务器列表。
func (h *PersonalController) ListMCP(c *gin.Context) {
	current := middleware.CurrentUser(c)
	items, err := h.items.ListMCPServers(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取列表失败")
		return
	}
	out := make([]responses.MCPServerResponse, 0, len(items))
	for i := range items {
		out = append(out, responses.NewMCPServer(&items[i]))
	}
	responses.OK(c, gin.H{"items": out})
}

// CreateMCP 新建 MCP 服务器。
func (h *PersonalController) CreateMCP(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.MCPServerRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	item, err := h.items.CreateMCPServer(c.Request.Context(), current, personal.MCPServerInput{
		Name:      req.Name,
		URL:       req.URL,
		Transport: req.Transport,
		Headers:   req.Headers,
		Enabled:   req.Enabled,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, gin.H{"server": responses.NewMCPServer(item)})
}

// UpdateMCP 修改 MCP 服务器。
func (h *PersonalController) UpdateMCP(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var path requests.IDRequest
	if err := path.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	var req requests.MCPServerRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	item, err := h.items.UpdateMCPServer(c.Request.Context(), current.ID, path.ID, personal.MCPServerInput{
		Name:      req.Name,
		URL:       req.URL,
		Transport: req.Transport,
		Headers:   req.Headers,
		Enabled:   req.Enabled,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, gin.H{"server": responses.NewMCPServer(item)})
}

// DeleteMCP 物理删除 MCP 服务器。
func (h *PersonalController) DeleteMCP(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	if err := h.items.DeleteMCPServer(c.Request.Context(), current.ID, req.ID); err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, nil)
}

// TestMCP 立即探测 MCP 服务器并返回工具名。
func (h *PersonalController) TestMCP(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	tools, err := h.items.ProbeMCPServer(c.Request.Context(), current.ID, req.ID)
	if err != nil {
		// 连接失败属于预期情况，把原因直接回给用户，便于排查
		responses.Fail(c, responses.CodeInvalidArgument, "连接失败："+err.Error())
		return
	}
	responses.OK(c, gin.H{"tools": tools})
}

// ListSkills 返回当前用户的 Skill 列表。
func (h *PersonalController) ListSkills(c *gin.Context) {
	current := middleware.CurrentUser(c)
	items, err := h.items.ListSkills(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取列表失败")
		return
	}
	out := make([]responses.SkillResponse, 0, len(items))
	for i := range items {
		out = append(out, responses.NewSkill(&items[i]))
	}
	responses.OK(c, gin.H{"items": out})
}

// UploadSkill 接收 .zip 并解析成 Skill。
func (h *PersonalController) UploadSkill(c *gin.Context) {
	current := middleware.CurrentUser(c)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "请选择要上传的 zip 文件")
		return
	}
	// 2MB 上限，比读取更早拒绝，避免把大文件读进内存
	if fileHeader.Size > 2<<20 {
		responses.Fail(c, responses.CodeInvalidArgument, "zip 文件不能超过 2MB")
		return
	}
	opened, err := fileHeader.Open()
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "读取文件失败")
		return
	}
	defer opened.Close()
	data, err := io.ReadAll(io.LimitReader(opened, 2<<20))
	if err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "读取文件失败")
		return
	}
	item, err := h.items.CreateSkill(c.Request.Context(), current, fileHeader.Filename, data)
	if err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, gin.H{"skill": responses.NewSkill(item)})
}

// UpdateSkill 修改名称或开关。
func (h *PersonalController) UpdateSkill(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var path requests.IDRequest
	if err := path.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	var req requests.SkillUpdateRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	item, err := h.items.UpdateSkill(c.Request.Context(), current.ID, path.ID, req.Name, req.Enabled)
	if err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, gin.H{"skill": responses.NewSkill(item)})
}

// DeleteSkill 物理删除 Skill。
func (h *PersonalController) DeleteSkill(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	if err := h.items.DeleteSkill(c.Request.Context(), current.ID, req.ID); err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, nil)
}

// fail 把业务错误翻译成统一信封。
func (h *PersonalController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, personal.ErrNotFound):
		responses.Fail(c, responses.CodeNotFound, "记录不存在")
	case errors.Is(err, personal.ErrDuplicate):
		responses.Fail(c, responses.CodeConflict, "名称已存在，请换一个")
	case errors.Is(err, personal.ErrQuotaExceeded):
		responses.Fail(c, responses.CodeQuotaExceeded, "已达当前套餐上限，升级后可继续添加")
	case errors.Is(err, personal.ErrInvalidInput):
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
	default:
		// 其余是 URL 校验等可直接展示的提示
		responses.Fail(c, responses.CodeInvalidArgument, err.Error())
	}
}
