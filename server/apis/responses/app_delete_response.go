package responses

// AppDeleteResponse 是删除应用的响应。
//
// 删除是「容器 + 数据卷 + 镜像 + 源码」一起清掉，不可恢复；
// 回传 app_id 让前端能从列表里精确移除该项，deleted 表示操作已成功。
// 前端在调用前必须二次确认，服务端这边固定给 deepapps 带 confirm=true。
//
// JSON 键名 app_id / deleted 与历史契约一致。
type AppDeleteResponse struct {
	// AppID 是被删除的应用 ID，前端用它从列表里删除对应项。
	AppID string `json:"app_id"`
	// Deleted 恒为 true：失败会走统一错误信封，不会返回这个结构。
	Deleted bool `json:"deleted"`
}

// NewAppDeleteResponse 组装删除响应；只有成功路径会构造它，所以 Deleted 固定为 true。
func NewAppDeleteResponse(appID string) AppDeleteResponse {
	return AppDeleteResponse{AppID: appID, Deleted: true}
}
