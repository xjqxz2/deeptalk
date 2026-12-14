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
