package requests

import "github.com/gin-gonic/gin"

// SetUserModelRequest 是管理员为某个用户指定模型的入参。
//
// ModelID 传 0 表示取消指定，回到「跟随平台默认」。
type SetUserModelRequest struct {
	ModelID uint `json:"model_id"` // 0 = 不指定
}

// Bind 绑定指定模型请求。
func (r *SetUserModelRequest) Bind(c *gin.Context) error {
	return c.ShouldBindJSON(r)
}
