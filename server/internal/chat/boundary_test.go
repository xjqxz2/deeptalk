package chat

import (
	"context"
	"strings"
	"testing"
)

// TestBoundaryPromptCoversRules 守住内容边界的关键条款。
//
// 这些句子是合规要求，被删掉或改软会直接影响模型行为，
// 所以用测试钉住——比靠人 review 系统提示词可靠。
func TestBoundaryPromptCoversRules(t *testing.T) {
	mustHave := []struct {
		fragment string
		reason   string
	}{
		{"色情", "必须禁止色情内容"},
		{"赌博", "必须禁止赌博内容"},
		{"毒品", "必须禁止毒品内容"},
		{"政治敏感", "必须限制政治敏感话题"},
		{"政治人物", "必须禁止评论/影射政治人物"},
		{"国家领导人", "必须禁止侮辱领导人"},
		{"历史伟人", "必须禁止侮辱历史伟人"},
		{"国旗国徽", "必须禁止侮辱国家象征"},
		{"分裂国家", "必须禁止分裂国家内容"},
		{"谣言", "必须禁止传播谣言"},
		{"损害个人权益或国家利益的应用", "应用同样受边界约束"},
		{"不要长篇说教", "拒绝方式要克制，不能变成说教"},
		{"不要复述违规内容", "拒绝时不得重复违规内容"},
	}
	for _, item := range mustHave {
		if !strings.Contains(boundaryPrompt, item.fragment) {
			t.Errorf("内容边界缺少「%s」：%s", item.fragment, item.reason)
		}
	}
}

// TestBoundaryPromptInjected 保证边界真的进了系统提示，而不只是定义了常量。
// 直接读源码会被重构骗过，所以这里走 buildHistoryFor 的真实拼装路径。
func TestBoundaryPromptInjected(t *testing.T) {
	svc, db := newShareTestService(t)
	// 造一条会话，让 buildHistoryFor 有上下文可取
	conv := &Conversation{UserID: 1, Title: "边界测试"}
	if err := db.Create(conv).Error; err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	history, _, err := svc.buildHistoryFor(context.Background(), 1, conv, 0, "")
	if err != nil {
		t.Fatalf("拼装历史失败: %v", err)
	}
	if len(history) == 0 {
		t.Fatal("没有系统消息")
	}
	system := history[0]
	if system.Role != "system" {
		t.Fatalf("第一条不是 system: %s", system.Role)
	}
	if !strings.Contains(system.Content, "内容边界") {
		t.Fatal("系统提示里没有内容边界")
	}
	if !strings.Contains(system.Content, "赌博") {
		t.Error("边界条款没进系统提示")
	}
}
