package c

import (
	"errors"

	"deeptalk/apis/middleware"
	"deeptalk/apis/requests"
	"deeptalk/apis/responses"
	"deeptalk/internal/schedule"

	"github.com/gin-gonic/gin"
)

// ScheduleController 管理当前用户的定时任务。
type ScheduleController struct {
	tasks *schedule.Service
}

// NewScheduleController 创建控制器。
func NewScheduleController(tasks *schedule.Service) *ScheduleController {
	return &ScheduleController{tasks: tasks}
}

// List 返回当前用户的全部任务。
func (h *ScheduleController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	items, err := h.tasks.List(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取定时任务失败")
		return
	}
	out := make([]responses.TaskResponse, 0, len(items))
	for i := range items {
		out = append(out, responses.NewTask(&items[i]))
	}
	responses.OK(c, gin.H{"items": out})
}

// Get 返回单条任务及其最近执行记录。
func (h *ScheduleController) Get(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	task, err := h.tasks.Get(c.Request.Context(), current.ID, req.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	runs, err := h.tasks.Runs(c.Request.Context(), current.ID, req.ID, 20)
	if err != nil {
		h.fail(c, err)
		return
	}
	out := make([]responses.TaskRunResponse, 0, len(runs))
	for i := range runs {
		out = append(out, responses.NewTaskRun(&runs[i]))
	}
	responses.OK(c, gin.H{"task": responses.NewTask(task), "runs": out})
}

// Stop 手动终止任务，之后不再触发。
func (h *ScheduleController) Stop(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	task, err := h.tasks.Stop(c.Request.Context(), current.ID, req.ID)
	if err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, gin.H{"task": responses.NewTask(task)})
}

// Delete 删除任务及其执行记录。
func (h *ScheduleController) Delete(c *gin.Context) {
	current := middleware.CurrentUser(c)
	var req requests.IDRequest
	if err := req.Bind(c); err != nil {
		responses.Fail(c, responses.CodeInvalidArgument, "参数不合法")
		return
	}
	if err := h.tasks.Delete(c.Request.Context(), current.ID, req.ID); err != nil {
		h.fail(c, err)
		return
	}
	responses.OK(c, nil)
}

// fail 把业务错误翻译成统一信封。
func (h *ScheduleController) fail(c *gin.Context, err error) {
	if errors.Is(err, schedule.ErrNotFound) {
		responses.Fail(c, responses.CodeNotFound, "任务不存在")
		return
	}
	_ = c.Error(err)
	responses.Fail(c, responses.CodeInternal, "操作失败")
}
