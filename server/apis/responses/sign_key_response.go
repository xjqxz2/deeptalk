package responses

// SignKeyResponse 是「重新下发会话签名密钥」的响应。
//
// 刷新页面后客户端内存里的密钥丢失，靠这个接口取回；
// 服务端只返回派生结果与标识，主密钥永不出服务端。
//
// 签名功能关闭时返回空对象 {}（两个字段都 omitempty），
// 与旧实现 responses.OK(c, gin.H{}) 的对外形状一致：
// 前端只会在启用签名的部署里读这两个字段。
//
// JSON 键名 sign_key_id / sign_key 与历史契约一致。
type SignKeyResponse struct {
	// SignKeyID 是会话签名密钥标识；空串表示签名功能未启用，字段被省略。
	SignKeyID string `json:"sign_key_id,omitempty"`
	// SignKey 是十六进制的派生密钥；空串表示签名功能未启用，字段被省略。
	SignKey string `json:"sign_key,omitempty"`
}

// NewSignKeyResponse 组装签名密钥响应；两参数都为空时得到空对象。
func NewSignKeyResponse(keyID, key string) SignKeyResponse {
	return SignKeyResponse{SignKeyID: keyID, SignKey: key}
}
