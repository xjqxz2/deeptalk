package requests

import "github.com/gin-gonic/gin"

// UpdateMemoryRequest 是「修正一条记忆」的 JSON 请求体。
//
// 只有 text 是必填：用户点编辑通常只想改说法，不希望被强制重选分类；
// kind 留空表示保留原分类。
type UpdateMemoryRequest struct {
	// Text 是修正后的记忆正文。
	// 上限 200 与 internal/memory.MaxItemRunes 保持一致——
	// 校验发生在入口，避免把超长内容带进业务层再被拒。
	Text string `json:"text" binding:"required,max=200"`

	// Kind 是记忆分类（style/profile/project/routine/preference/relation/other）。
	// 留空表示不改；非法值由业务层按「其它」兜底，不在这里拦。
	Kind string `json:"kind" binding:"max=16"`
}

// Bind 解析并校验 JSON 请求体。
func (r *UpdateMemoryRequest) Bind(c *gin.Context) error {
	return c.ShouldBindJSON(r)
}
