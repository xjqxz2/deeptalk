package responses

import "deeptalk/internal/chat"

// InterjectionQueuedResponse 是「生成中插话」入队成功的响应。
//
// 插话不是立刻发给模型：它先入队，等当前一轮结束后由同一条流继续处理，
// 所以响应重点在 queued=true 与入队条目的 id / 内容，
// 前端据此在界面上显示「已插话，等待发送」的临时气泡。
//
// JSON 键名 queued / id / content 与历史契约一致。
type InterjectionQueuedResponse struct {
	// Queued 表示已成功入队；false 只会在异常分支构造（正常路径恒为 true）。
	Queued bool `json:"queued"`
	// ID 是插话记录主键，用于前端定位这条临时气泡。
	ID uint `json:"id"`
	// Content 是插话正文，回显给前端确认内容没丢。
	Content string `json:"content"`
}

// NewInterjectionQueuedResponse 组装插话入队响应。
//
// 入参用指针：chat.Interjection 约 100 字节且可能为 nil，
// nil 时返回 Queued=false 而不是 panic（防御式，正常调用不会传 nil）。
func NewInterjectionQueuedResponse(item *chat.Interjection) InterjectionQueuedResponse {
	if item == nil {
		return InterjectionQueuedResponse{}
	}
	return InterjectionQueuedResponse{Queued: true, ID: item.ID, Content: item.Content}
}
