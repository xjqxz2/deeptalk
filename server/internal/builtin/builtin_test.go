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

// TestAppSkillBansExternalUI 守住「零依赖界面」这条硬要求。
//
// 模型很容易顺手写一个 CDN 的 Tailwind/Bootstrap，那种应用在沙箱 iframe 里
// 只要外网抖一下就是白板，而且不报错。所以禁令必须写死在技能里。
func TestAppSkillBansExternalUI(t *testing.T) {
	var content string
	for _, skill := range Skills() {
		if skill.Slug == "app-development" {
			content = skill.Content
		}
	}
	if content == "" {
		t.Fatal("找不到 app-development 技能")
	}
	must := []string{
		"不允许任何第三方 UI 库", // 总要求
		"CDN",           // 点名 CDN
		"unpkg",         // 举出具体会被误用的域名
		"jsdelivr",
		"Tailwind", // 点名常见框架
		"Bootstrap",
		"Google Fonts",         // 外部字体
		"图表库",                  // 图表也要手写
		"--brand",              // 必须给设计令牌模板
		"prefers-color-scheme", // 深浅色
		".card",                // 模板里的类要真的存在
		"内联 SVG",               // 图标方案
	}
	for _, item := range must {
		if !strings.Contains(content, item) {
			t.Errorf("界面规范缺少「%s」", item)
		}
	}
	// 模板必须真的包含可复制的 CSS，而不是只说一句「写好看点」
	if !strings.Contains(content, "```css") {
		t.Error("缺少可直接复制的 CSS 模板")
	}
}

// TestAppSkillNamespacesMCPTools 守住「应用 MCP 工具必须带 app_ 命名空间」这条硬要求。
//
// 模型看到的工具来自内置、deepapps、外部 MCP、用户 MCP 四个来源。
// 应用如果占用 app_create / app_deploy 这类平台管理名，等于抢走建应用的能力，
// 而平台侧只会静默忽略它——最后表现成「功能写了却调不到」。所以命名规则写死在技能里。
func TestAppSkillNamespacesMCPTools(t *testing.T) {
	var content string
	for _, item := range Skills() {
		if item.Slug == "app-development" {
			content = item.Content
			break
		}
	}
	if content == "" {
		t.Fatal("没有找到 app-development 技能")
	}
	// 必须给出三段式命名形状
	for _, want := range []string{
		"app_<应用短名>_<动作>",
		"app_ledger_add",
		"不许占用系统工具名",
		"不许用两段名",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("技能里缺少 MCP 命名要求：%q", want)
		}
	}
	// 必须点名那些不能占用的平台管理名
	for _, reserved := range []string{"app_create", "app_deploy", "app_request", "web_search", "user_store"} {
		if !strings.Contains(content, reserved) {
			t.Errorf("技能里没有列出保留名：%q", reserved)
		}
	}
}

// TestAppSkillDistinguishesQueryFromBuild 守住「查询已有应用」和「新建应用」的区分。
//
// 踩过的坑：技能里原本写的是「一次性计算、纯文案、查询结果 → 直接回答，别建应用」。
// 本意是「别为了查一次就新做一个」，但模型读成「查询类请求直接答、别碰应用」，
// 于是问「我这个月花了多少」时它凭印象编数字，不去查用户早就建好的账本。
func TestAppSkillDistinguishesQueryFromBuild(t *testing.T) {
	var content string
	for _, item := range Skills() {
		if item.Slug == "app-development" {
			content = item.Content
			break
		}
	}
	if content == "" {
		t.Fatal("没有找到 app-development 技能")
	}
	if strings.Contains(content, "查询结果 → 直接回答") {
		t.Error("旧的冲突规则还在：它会让模型把「查自己的数据」当成「直接回答」")
	}
	for _, want := range []string{
		"问的是他自己已有的数据",
		"不是直接回答，也不是新建应用",
		"app_request",
		"不要碰应用",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("技能里缺少区分说明：%q", want)
		}
	}
}
