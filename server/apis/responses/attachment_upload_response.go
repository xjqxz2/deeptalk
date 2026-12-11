package responses

import "deeptalk/internal/attachment"

// AttachmentUploadResponse 是附件上传成功后的响应。
//
// 只下发 attachment.Info（id/name/mime/size/width/height/url/kind/chars），
// 不下发服务端内部 Asset 里的 Path 与 Text：
//   - Path 是服务端文件系统实现细节，暴露给前端既无用也不安全；
//   - Text 是文档抽取出的正文（最多 12000 字），前端渲染用不到，
//     却会让上传响应体显著变大。
//
// JSON 键名与历史契约完全一致（attachment + Info 自身的字段名），
// 前端 ui/c 按 attachment.url / attachment.id 读取，不能改名。
type AttachmentUploadResponse struct {
	// Attachment 是上传成功后的附件元数据。
	// 其中 URL 可直接用于图片展示与后续消息引用，Kind 区分 image / document。
	Attachment attachment.Info `json:"attachment"`
}

// NewAttachmentUploadResponse 组装附件上传响应。
//
// 入参用值类型：attachment.Info 只有几十字节且响应层只读，
// 没必要为了指针而指针（见 AGENTS.md 第 8 节指针约定）。
func NewAttachmentUploadResponse(info attachment.Info) AttachmentUploadResponse {
	return AttachmentUploadResponse{Attachment: info}
}
