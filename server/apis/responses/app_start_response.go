package responses

// AppStartResponse 是启动应用的响应。
//
// 启动成功后容器重新可用，回传 app_id 与 started 让前端就地更新状态徽标；
// 真正的可用性（健康检查）由 deepapps 保证，这里只确认命令已受理。
//
// JSON 键名 app_id / started 与历史契约一致。
type AppStartResponse struct {
	// AppID 是被启动的应用 ID。
	AppID string `json:"app_id"`
	// Started 恒为 true：失败会走统一错误信封，不会返回这个结构。
	Started bool `json:"started"`
}

// NewAppStartResponse 组装启动响应；只有成功路径会构造它，所以 Started 固定为 true。
func NewAppStartResponse(appID string) AppStartResponse {
	return AppStartResponse{AppID: appID, Started: true}
}
