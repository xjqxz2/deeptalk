package responses

// DeletedResponse 是「删除成功」的通用响应。
//
// 后台删除用户、删除记忆等接口只需告诉调用方已删除，
// 以前各控制器写 gin.H{"deleted": true}，形状重复且契约不可审查；
// 统一成命名结构后键名 deleted 保持不变，前端读取方式无需改动。
//
// 注意与 OKResponse 的区别：OKResponse 对应 {"ok": true}，
// 这里的键名是 deleted，不能互相替代（换键等于改契约）。
type DeletedResponse struct {
	// Deleted 恒为 true；失败会走统一信封的 code 字段，不会返回这个结构。
	Deleted bool `json:"deleted"`
}

// NewDeleted 返回删除成功标记。
func NewDeleted() DeletedResponse {
	return DeletedResponse{Deleted: true}
}
