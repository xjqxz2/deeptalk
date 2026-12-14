package chat

import (
	"context"
	"strings"
	"testing"

	"deeptalk/internal/mcp"
)

// stubAppClient 是 AppClient 的测试桩：只声明工具目录，不真的连 deepapps。
// 存在意义是让 s.apps != nil，从而 appDataPrompt / appPrompt 会被拼进提示词。
type stubAppClient struct{}

func (stubAppClient) Tools(context.Context, uint) []mcp.ToolInfo {
	return []mcp.ToolInfo{{Name: "app_list", Description: "列出应用"}}
}

func (stubAppClient) CallTool(context.Context, uint, string, any) (string, error) {
	return "{}", nil
}

// TestAppDataPromptPlacedBeforeSkills 守住「应用是数据源」的位置。
//
// 踩过的坑：这段原来接在 9000 多字的开发技能之后、标题还是「应用开发」，
// 模型把它理解成「用户要我做东西时怎么建」，于是只有把话说得非常明确
// （「去我的日记本里查」）才会去查应用。数据源判断每轮都可能用到，
// 必须排在技能之前，靠近人格与工作方式。
func TestAppDataPromptPlacedBeforeSkills(t *testing.T) {
	svc, db := newShareTestService(t)
	svc.apps = stubAppClient{} // NewService 把 cfg.Apps 拷进了字段，改 cfg 不生效

	conv := &Conversation{UserID: 1, Title: "应用触发测试"}
	if err := db.Create(conv).Error; err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	history, _, err := svc.buildHistoryFor(context.Background(), 1, conv, 0, "")
	if err != nil {
		t.Fatalf("拼装历史失败: %v", err)
	}
	system := history[0].Content

	dataAt := strings.Index(system, "他的应用（先看一眼再回答）")
	// 注意：不能用「做 AI 应用（AI_APP）」当标记——contentBoundary 第 7 条里也有这句话，
	// 会匹配到边界提示词而不是技能正文。用技能里独有的句子。
	skillAt := strings.Index(system, "界面：零依赖")
	devAt := strings.Index(system, "应用开发（AI_APP）")

	if dataAt < 0 {
		t.Fatal("提示词里没有「应用是数据源」那一段")
	}
	if skillAt < 0 {
		t.Fatal("提示词里没有应用开发技能")
	}
	if dataAt > skillAt {
		t.Error("数据源说明必须排在开发技能之前，否则会被压掉")
	}
	if devAt >= 0 && devAt < dataAt {
		t.Error("开发说明不应排在数据源之前")
	}

	// 触发信号必须写清楚，否则模型无法把模糊问法和「查应用」联系起来
	for _, signal := range []string{"花了多少", "待办", "我记过什么", "app_list", "app_request"} {
		if !strings.Contains(system, signal) {
			t.Errorf("数据源说明缺少触发信号：%q", signal)
		}
	}
}

// TestAppPromptHasNoDuplicatedDataSource appPrompt 只讲「怎么建」，
// 不再重复数据源口径——两处措辞不一致会让模型收到互相削弱的指令。
func TestAppPromptHasNoDuplicatedDataSource(t *testing.T) {
	if strings.Contains(appPrompt, "应用是数据来源") {
		t.Error("appPrompt 里还留着重复的数据源说明，应当只在 appDataPrompt 里讲")
	}
	if strings.Contains(appPrompt, "先 app_list 看他有哪些应用") {
		t.Error("appPrompt 里还留着重复的查应用指令")
	}
	if !strings.Contains(appPrompt, "本段只讲**怎么建、怎么改、怎么排障**") {
		t.Error("appPrompt 应当明确自己只负责开发部分")
	}
	if !strings.Contains(appDataPrompt, "先查再答") {
		t.Error("appDataPrompt 缺少「先查再答」的核心口径")
	}
}

// TestAppHabitInsideAnswerChecklist 守住「他的数据先看应用」这条习惯的位置。
//
// 踩过的坑：这条规则曾经只是一个独立小节，模型可以整段跳过，于是问「我这个月花了多少」
// 直接凭印象编数字。把它做成「回答原则」的第 14 条——模型每个问题都会过一遍的决策清单——
// 才会在「我该怎么答」这一步被想起来。
func TestAppHabitInsideAnswerChecklist(t *testing.T) {
	svc, db := newShareTestService(t)
	svc.apps = stubAppClient{}
	conv := &Conversation{UserID: 1, Title: "习惯位置"}
	if err := db.Create(conv).Error; err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	history, _, err := svc.buildHistoryFor(context.Background(), 1, conv, 0, "")
	if err != nil {
		t.Fatalf("拼装历史失败: %v", err)
	}
	system := history[0].Content

	habitAt := strings.Index(system, "这是不是他在应用里记过的东西")
	if habitAt < 0 {
		t.Fatal("提示词里没有「先看他应用里记过没有」这条习惯")
	}
	// 必须紧接在回答原则第 13 条之后、内容边界之前
	item13At := strings.Index(system, "13. 当用户要求卡片")
	boundaryAt := strings.Index(system, "内容边界")
	if item13At < 0 || boundaryAt < 0 {
		t.Fatal("找不到回答原则第 13 条或内容边界")
	}
	if habitAt < item13At {
		t.Error("这条习惯应当排在回答原则第 13 条之后")
	}
	if habitAt > boundaryAt {
		t.Error("这条习惯必须排在内容边界之前，否则会被边界提示压到后面")
	}
	if !strings.Contains(system, "14. 回答之前先想一句") {
		t.Error("应当作为回答原则的第 14 条出现（编号本身就是清单的一部分）")
	}
}

// TestAppHabitAbsentWithoutApps 没有启用应用容器时，不能提 app_list。
func TestAppHabitAbsentWithoutApps(t *testing.T) {
	svc, db := newShareTestService(t)
	svc.apps = nil
	conv := &Conversation{UserID: 1, Title: "无应用"}
	if err := db.Create(conv).Error; err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	history, _, err := svc.buildHistoryFor(context.Background(), 1, conv, 0, "")
	if err != nil {
		t.Fatalf("拼装历史失败: %v", err)
	}
	system := history[0].Content
	if strings.Contains(system, "这是不是他在应用里记过的东西") {
		t.Error("没有启用应用容器时不应出现「先看应用」这条习惯")
	}
	// 注意：内置技能 app-development 对所有用户生效，里面提到 app_list / app_create 是既有设计
	// （deepapps 关闭时这些工具确实不存在，但技能本身不按开关裁剪）。这里只断言本包新增的
	// 习惯条目不能出现——那是按 s.apps != nil 条件拼接的。
	if strings.Contains(system, "14. 回答之前先想一句") {
		t.Error("没有启用应用容器时不应出现第 14 条习惯")
	}
}
