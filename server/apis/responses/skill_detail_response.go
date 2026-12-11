package responses

import "deeptalk/internal/personal"

// SkillDetailResponse 是单个 Skill 的包装响应。
//
// 上传与改开关 / 改名都回这个结构：前端拿到服务端最终记录后
// 就地替换列表项，不需要再拉一次列表。
//
// JSON 键名 skill 与历史契约一致，前端从 data.skill 取记录。
type SkillDetailResponse struct {
	// Skill 是保存后的 Skill 记录；正文不下发（列表与详情一致口径）。
	Skill SkillResponse `json:"skill"`
}

// NewSkillDetailResponse 组装单个 Skill 响应。
func NewSkillDetailResponse(item *personal.Skill) SkillDetailResponse {
	return SkillDetailResponse{Skill: NewSkill(item)}
}
