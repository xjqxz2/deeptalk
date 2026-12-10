package chat

import (
	"strings"
	"testing"
)

// TestSkillPromptIncludesBuiltin 守住「内置技能对所有用户生效」。
// 内置技能不依赖数据库与 userID：即使没有 personal 服务、userID 为 0 也要注入。
func TestSkillPromptIncludesBuiltin(t *testing.T) {
	var svc Service // personal 为 nil，模拟未装配用户技能的情况
	got := svc.skillPrompt(nil, 0)
	if got == "" {
		t.Fatal("内置技能没有进入系统提示")
	}
	mustHave := []string{"下面是技能说明", "### 内置技能", "接口设计", "应用面板"}
	for _, fragment := range mustHave {
		if !strings.Contains(got, fragment) {
			t.Errorf("系统提示缺少 %q", fragment)
		}
	}
	// 正文里的标题不该重复出现两次（一次来自 Name，一次来自正文）
	if strings.Count(got, "# 做 AI 应用") != 1 {
		t.Errorf("标题重复：出现 %d 次", strings.Count(got, "# 做 AI 应用"))
	}
}

// TestSkillPromptBudget 保证超长内容被截断而不是无限膨胀。
func TestSkillPromptBudget(t *testing.T) {
	var svc Service
	got := svc.skillPrompt(nil, 0)
	if len([]rune(got)) > 20000 {
		t.Fatalf("技能片段超预算: %d 字符", len([]rune(got)))
	}
}
