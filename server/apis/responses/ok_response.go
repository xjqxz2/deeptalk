package responses

// OKResponse 是「只告诉调用方成功、没有业务数据」的通用响应。
//
// 很多写操作（删除、切换开关、停止任务）只需要回一个成功标记，
// 以前各控制器直接写 gin.H{"ok": true}，形成大量重复且不可审查的匿名结构。
// 统一成这个命名结构后，契约是可见的。
type OKResponse struct {
	// OK 恒为 true；失败走 Envelope 的 code 字段，不会返回这个结构。
	OK bool `json:"ok"`
}

// NewOK 返回成功标记。
func NewOK() OKResponse {
	return OKResponse{OK: true}
}
