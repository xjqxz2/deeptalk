package responses

import (
	"time"

	"deeptalk/internal/memory"
)

// MemoryItemResponse 是单条长期记忆的响应结构。
//
// 字段与前端 src/services/memory.ts 的 MemoryItem 一一对应，
// JSON 键名不可随意更改，否则前端读不到。
type MemoryItemResponse struct {
	ID uint `json:"id"` // 记忆 ID，删除与修改用它定位
	// Kind 是分类：style / profile / project / routine / preference / relation / other。
	// 前端据此分组展示。
	Kind string `json:"kind"`
	// Text 是记忆正文，第三人称一句话，最长 memory.MaxItemRunes（200）字。
	Text string `json:"text"`
	// Pinned 表示用户手动改过或固定过，自动淘汰时不会删除。
	Pinned bool `json:"pinned"`
	// SourceConversationID 是这条记忆从哪个会话提炼出来的，0 表示未知。
	// 保留来源是为了让用户能确认「它怎么知道的」。
	SourceConversationID uint      `json:"source_conversation_id"`
	CreatedAt            time.Time `json:"created_at"` // 创建时间
	UpdatedAt            time.Time `json:"updated_at"` // 最后修改时间
}

// MemoryListResponse 是「小橘对你的了解」页面的列表响应。
type MemoryListResponse struct {
	Items []MemoryItemResponse `json:"items"` // 记忆列表，按固定优先、更新时间倒序
	// Enabled 是自动学习开关：关闭后不再从新对话提炼，已有记忆保留。
	Enabled bool `json:"enabled"`
	// Inject 是对话注入开关：关闭后回答不带记忆，记忆本身不删。
	Inject bool `json:"inject"`
	// LastRun 是上次整理时间；从未整理过时为 nil 并被省略。
	// 用指针而不是 time.Time：零值会被序列化成 "0001-01-01T00:00:00Z"，
	// 前端会把当成真实时间显示成「上次整理：0001-01-01」，比不显示更糟。
	LastRun *time.Time `json:"last_run,omitempty"`
	// LastError 是上次整理失败的原因，空串表示上次成功或无记录。
	LastError string `json:"last_error"`
	// Message 只在读取开关状态失败时出现，用于告诉用户「状态没取到」，
	// 而不是编造一个 enabled=true 让用户误以为记忆已生效。
	Message string `json:"message,omitempty"`
}

// NewMemoryItemResponse 把领域模型转成响应结构。
// 入参用值类型：Memory 结构体不大，且响应层只读不改。
func NewMemoryItemResponse(item memory.Memory) MemoryItemResponse {
	return MemoryItemResponse{
		ID:                   item.ID,
		Kind:                 item.Kind,
		Text:                 item.Text,
		Pinned:               item.Pinned,
		SourceConversationID: item.SourceConversationID,
		CreatedAt:            item.CreatedAt,
		UpdatedAt:            item.UpdatedAt,
	}
}

// NewMemoryListResponse 组装记忆列表响应；items 为空时返回空数组而不是 null，
// 避免前端 forEach 时炸掉。
func NewMemoryListResponse(items []memory.Memory, profile *memory.Profile) MemoryListResponse {
	out := MemoryListResponse{Items: make([]MemoryItemResponse, 0, len(items))}
	for i := range items {
		out.Items = append(out.Items, NewMemoryItemResponse(items[i]))
	}
	if profile != nil {
		out.Enabled = profile.Enabled
		out.Inject = profile.Inject
		// 零值不上报，交给前端显示「暂无」
		if !profile.LastRun.IsZero() {
			last := profile.LastRun
			out.LastRun = &last
		}
		out.LastError = profile.LastError
	}
	return out
}
