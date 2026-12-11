package responses

// AppStopResponse 是停止应用的响应。
//
// 停止只让容器退出，不删数据卷与镜像，之后还能再启动；
// 回传 app_id 与 stopped 让前端就地更新该应用的状态徽标。
//
// JSON 键名 app_id / stopped 与历史契约一致。
type AppStopResponse struct {
	// AppID 是被停止的应用 ID。
	AppID string `json:"app_id"`
	// Stopped 恒为 true：失败会走统一错误信封，不会返回这个结构。
	Stopped bool `json:"stopped"`
}

// NewAppStopResponse 组装停止响应；只有成功路径会构造它，所以 Stopped 固定为 true。
func NewAppStopResponse(appID string) AppStopResponse {
	return AppStopResponse{AppID: appID, Stopped: true}
}
