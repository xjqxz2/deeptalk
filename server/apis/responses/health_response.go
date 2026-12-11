package responses

// HealthResponse 是健康检查的响应结构。
//
// 这个接口给负载均衡与部署脚本轮询用，只要 status 为 "ok" 就代表进程活着。
// 以前直接写 gin.H{"status": "ok"}，改成命名结构后契约可见、可生成文档。
type HealthResponse struct {
	// Status 固定为 "ok"；进程活着才会返回这个结构，失败走错误信封。
	Status string `json:"status"`
}

// HealthOK 返回健康检查的默认响应。
func HealthOK() HealthResponse {
	return HealthResponse{Status: "ok"}
}
