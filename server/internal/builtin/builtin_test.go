package builtin

import (
	"strings"
	"testing"
)

// TestSkillsLoaded 保证内置技能确实被打进了二进制。
// 曾经常见的坏法：改了 embed 路径或文件后缀，编译照过，运行时技能静默消失。
func TestSkillsLoaded(t *testing.T) {
	items := Skills()
	if len(items) == 0 {
		t.Fatal("没有任何内置技能，检查 skills/*.md 是否被 embed 到")
	}
	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			t.Errorf("%s: 缺少标题", item.Slug)
		}
		if strings.TrimSpace(item.Content) == "" {
			t.Errorf("%s: 正文为空", item.Slug)
		}
	}
}

// TestAppSkillCoversContract 守住应用开发技能里的关键口径。
// 这些句子是产品约定，被改掉会直接影响模型行为（例如又开始把链接贴给用户）。
func TestAppSkillCoversContract(t *testing.T) {
	var found *Skill
	for index := range skills {
		if skills[index].Slug == "app-development" {
			found = &skills[index]
			break
		}
	}
	if found == nil {
		t.Fatal("缺少 app-development 内置技能")
	}
	mustHave := []struct {
		fragment string
		reason   string
	}{
		{"不要把应用的 URL 贴给用户", "必须提醒不要把应用地址贴给用户"},
		{"应用面板", "必须指引用右侧应用面板打开"},
		{"接口设计", "必须包含接口设计约定"},
		{"log_tail", "必须提醒原样转述部署失败原因"},
		{"manifest.webmanifest", "必须要求应用带 PWA manifest"},
		{"icon.svg", "必须要求应用有自己的 LOGO"},
		{"window.self === window.top", "必须提醒 SW 只能在非 iframe 环境注册"},
		{"try/catch", "必须提醒 SW 注册要兜住异常，否则面板里会白屏"},
		{"/data/app.db", "必须指明 SQLite 放在持久卷上，否则重新部署数据就没了"},
		{"localStorage", "必须明确禁止用 localStorage 存业务数据"},
	}
	for _, item := range mustHave {
		if !strings.Contains(found.Content, item.fragment) {
			t.Errorf("app-development 缺少「%s」：%s", item.fragment, item.reason)
		}
	}
}

// TestSkillsSorted 保证顺序稳定，否则系统提示每轮都可能变，缓存全失效。
func TestSkillsSorted(t *testing.T) {
	items := Skills()
	for i := 1; i < len(items); i++ {
		if items[i-1].Slug > items[i].Slug {
			t.Fatalf("内置技能未按 Slug 排序: %s 在 %s 之前", items[i-1].Slug, items[i].Slug)
		}
	}
}
