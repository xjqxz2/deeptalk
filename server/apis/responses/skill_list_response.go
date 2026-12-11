package responses

import "deeptalk/internal/personal"

// SkillListResponse 是「我的 Skill」列表响应。
//
// Skill 正文（Content）不在列表里下发：一个技能包可能有上万字，
// 列表只需要 id / 名称 / 描述 / 大小 / 开关用于展示与管理。
//
// JSON 键名 items 与历史契约一致。
type SkillListResponse struct {
	// Items 是 Skill 列表；始终是数组（不是 null），空列表前端显示引导文案。
	Items []SkillResponse `json:"items"`
}

// NewSkillListResponse 由领域模型批量组装列表响应。
// 入参用 slice 头部，循环里逐项取指针，不复制 Skill 本体。
func NewSkillListResponse(items []personal.Skill) SkillListResponse {
	out := make([]SkillResponse, 0, len(items))
	for i := range items {
		out = append(out, NewSkill(&items[i]))
	}
	return SkillListResponse{Items: out}
}
