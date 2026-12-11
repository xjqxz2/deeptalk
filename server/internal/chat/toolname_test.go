package chat

import "testing"

// TestValidateAppToolName 应用对外 MCP 工具名的命名规则。
//
// 这条规则的意义：模型看到的工具来自多个来源，撞名会让「本该建应用的 app_create」
// 被应用自己的实现顶掉。测试覆盖合法三段名、以及各类必须拒绝的形态。
func TestValidateAppToolName(t *testing.T) {
	valid := []string{
		"app_ledger_add",
		"app_ledger_list",
		"app_ledger_delete",
		"app_note2_save",      // 应用名允许数字
		"app_diary_get_today", // 动作可以含下划线
	}
	for _, name := range valid {
		if err := ValidateAppToolName(name); err != nil {
			t.Errorf("合法名字 %q 被拒: %v", name, err)
		}
	}

	invalid := []struct {
		name string
		why  string
	}{
		{"", "空名"},
		{"app_list", "与 deepapps 管理名重名"},
		{"app_create", "与 deepapps 管理名重名"},
		{"app_deploy", "与 deepapps 管理名重名"},
		{"web_search", "与内置工具重名"},
		{"user_store", "与内置工具重名"},
		{"ledger_add", "缺少 app_ 前缀"},
		{"app_ledger", "只有两段，形状与平台管理名混淆"},
		{"app_Ledger_add", "含大写字母"},
		{"app_ledger_add!", "含非法字符"},
	}
	for _, item := range invalid {
		if err := ValidateAppToolName(item.name); err == nil {
			t.Errorf("非法名字 %q（%s）应被拒绝", item.name, item.why)
		}
	}
}

// TestSystemToolNamesCoverBuiltins 系统保留名必须覆盖全部内置工具，
// 否则新增内置工具时忘了登记，就会被应用 MCP 抢走。
func TestSystemToolNamesCoverBuiltins(t *testing.T) {
	for _, name := range []string{
		webSearchTool.Function.Name,
		browserTool.Function.Name,
		renderUITool.Function.Name,
		memoSaveTool.Function.Name,
		memoSearchTool.Function.Name,
		scheduleTaskTool.Function.Name,
		storeTool.Function.Name,
	} {
		if !IsSystemToolName(name) {
			t.Errorf("内置工具 %q 没有登记到 systemToolNames，应用 MCP 可能占用它", name)
		}
	}
}
