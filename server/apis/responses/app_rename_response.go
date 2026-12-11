package responses

// AppRenameResponse 是应用改名的响应。
//
// deepapps 没有改名能力，这里改的是「小橘侧」的显示别名（只影响面板里显示的名字），
// 所以回传 app_id 与最终生效的 name，前端据此就地更新列表项，
// 不需要再拉一次完整列表。
//
// JSON 键名 app_id / name 与历史契约一致。
type AppRenameResponse struct {
	// AppID 是被改名的应用 ID（app_ 前缀的短串）。
	AppID string `json:"app_id"`
	// Name 是保存后的显示名；空串表示恢复原名，前端按空串显示默认名称。
	Name string `json:"name"`
}

// NewAppRenameResponse 组装改名响应。
func NewAppRenameResponse(appID, name string) AppRenameResponse {
	return AppRenameResponse{AppID: appID, Name: name}
}
