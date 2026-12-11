package c

import (
	"errors"

	"deeptalk/apis/middleware"
	"deeptalk/apis/responses"
	"deeptalk/internal/store"

	"github.com/gin-gonic/gin"
)

// StoreController 让用户查看与清理自己的私有存储。
// 写入只通过 AI 工具完成，这里不提供创建接口，避免变成通用网盘。
type StoreController struct {
	store *store.Service
}

// NewStoreController 创建控制器。
func NewStoreController(userStore *store.Service) *StoreController {
	return &StoreController{store: userStore}
}

// List 返回键名、用量与总量配额；不返回明文值。
func (h *StoreController) List(c *gin.Context) {
	current := middleware.CurrentUser(c)
	items, err := h.store.List(c.Request.Context(), current.ID, c.Query("prefix"))
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取存储失败")
		return
	}
	usage, err := h.store.Usage(c.Request.Context(), current.ID)
	if err != nil {
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取用量失败")
		return
	}
	responses.OK(c, responses.NewStoreListResponse(items, usage))
}

// Get 返回某条记录的值。
// 值可能是 Cookie / Token，前端默认遮住，用户点「显示」才展开；这里按需返回，
// 不做脱敏是因为用户有权查看自己的数据，脱敏反而让人无法核对内容。
func (h *StoreController) Get(c *gin.Context) {
	current := middleware.CurrentUser(c)
	key := c.Query("key")
	if key == "" {
		responses.Fail(c, responses.CodeInvalidArgument, "缺少 key 参数")
		return
	}
	value, note, err := h.store.Get(c.Request.Context(), current.ID, key)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			responses.Fail(c, responses.CodeNotFound, "该项不存在")
			return
		}
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "读取失败")
		return
	}
	responses.OK(c, responses.NewStoreEntryResponse(key, value, note))
}

// Delete 删除一条记录。
func (h *StoreController) Delete(c *gin.Context) {
	current := middleware.CurrentUser(c)
	key := c.Query("key")
	if key == "" {
		responses.Fail(c, responses.CodeInvalidArgument, "缺少 key 参数")
		return
	}
	if err := h.store.Delete(c.Request.Context(), current.ID, key); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			responses.Fail(c, responses.CodeNotFound, "该项不存在")
			return
		}
		_ = c.Error(err)
		responses.Fail(c, responses.CodeInternal, "删除失败")
		return
	}
	responses.OK(c, nil)
}
