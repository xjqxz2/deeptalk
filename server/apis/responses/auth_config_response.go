package responses

// AuthConfigResponse 是登录 / 注册页需要的公开配置。
//
// 这些值必须在**未登录**时也能拿到，所以它是匿名接口响应；
// 只包含页面展示与开关判断用的信息，不含任何密钥。
//
// JSON 键名 allow_registration / has_users / site_name / web_search_enabled
// 与历史契约一致。
type AuthConfigResponse struct {
	// AllowRegistration 表示当前是否开放注册（管理员可在后台关闭）。
	AllowRegistration bool `json:"allow_registration"`
	// HasUsers 表示系统里是否已有用户：false 时前端提示「先创建第一个账号」。
	// 注意管理员只能由迁移写入，注册不会产生管理员，这个字段只用于引导文案。
	HasUsers bool `json:"has_users"`
	// SiteName 是站点名称，登录页标题用；默认「小橘」，可在后台改。
	SiteName string `json:"site_name"`
	// WebSearchEnabled 表示后端是否装配了联网检索能力，前端据此显示搜索开关。
	WebSearchEnabled bool `json:"web_search_enabled"`
}

// NewAuthConfigResponse 组装公开配置响应。
func NewAuthConfigResponse(allowRegistration, hasUsers bool, siteName string, webSearchEnabled bool) AuthConfigResponse {
	return AuthConfigResponse{
		AllowRegistration: allowRegistration,
		HasUsers:          hasUsers,
		SiteName:          siteName,
		WebSearchEnabled:  webSearchEnabled,
	}
}
