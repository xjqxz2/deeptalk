package memory

import (
	"context"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/m.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(db)
}

// TestApplyAndPrompt 记忆写入后要能渲染进提示词，并按类别归组。
func TestApplyAndPrompt(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	added, err := svc.Apply(ctx, 1, 10, []Additions{
		{Kind: KindProfile, Text: "在宁波做后端开发"},
		{Kind: KindPrefer, Text: "喜欢简短直接的回复"},
	})
	if err != nil || added != 2 {
		t.Fatalf("写入失败: added=%d err=%v", added, err)
	}
	prompt := svc.Prompt(ctx, 1)
	if !strings.Contains(prompt, "长期记忆") {
		t.Fatal("提示词缺少记忆区块")
	}
	if !strings.Contains(prompt, "在宁波做后端开发") {
		t.Error("内容没进提示词")
	}
	// 不能出现「根据我的记忆」这类生硬说法被写进提示要求里
	if !strings.Contains(prompt, "不要生硬复述") {
		t.Error("缺少使用口径说明")
	}
}

// TestApplyDedup 重复内容不能反复堆叠。
func TestApplyDedup(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 1, 1, []Additions{{Kind: KindProfile, Text: "在宁波做后端开发"}})
	// 只差标点与空格，应当视为同一条
	added, err := svc.Apply(ctx, 1, 1, []Additions{{Kind: KindProfile, Text: "在宁波做后端开发。"}})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if added != 0 {
		t.Errorf("重复内容不该再写入，实际写了 %d 条", added)
	}
}

// TestDisabledHidesPrompt 关掉自动学习后，记忆不再注入。
func TestDisabledHidesPrompt(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 2, 1, []Additions{{Kind: KindProfile, Text: "养了一只猫"}})
	if svc.Prompt(ctx, 2) == "" {
		t.Fatal("开启时应当有内容")
	}
	if err := svc.SetEnabled(ctx, 2, false); err != nil {
		t.Fatalf("关闭失败: %v", err)
	}
	if got := svc.Prompt(ctx, 2); got != "" {
		t.Errorf("关闭后不该注入，实际还有: %s", got)
	}
	// 记忆本身保留，重新打开还能看到
	items, _ := svc.List(ctx, 2)
	if len(items) != 1 {
		t.Errorf("关闭不该删数据，实际 %d 条", len(items))
	}
}

// TestLimitEvictsOldest 超过上限时淘汰最旧的未固定条目。
func TestLimitEvictsOldest(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	items := make([]Additions, 0, MaxItems+5)
	for i := 0; i < MaxItems+5; i++ {
		items = append(items, Additions{Kind: KindOther, Text: "条目" + strings.Repeat("x", i+1)})
	}
	if _, err := svc.Apply(ctx, 3, 1, items); err != nil {
		t.Fatalf("批量写入失败: %v", err)
	}
	rows, _ := svc.List(ctx, 3)
	if len(rows) > MaxItems {
		t.Errorf("超过上限没有淘汰: %d > %d", len(rows), MaxItems)
	}
}

// TestUpdatePins 用户手改过的记忆要固定，避免被自动淘汰。
func TestUpdatePins(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 4, 1, []Additions{{Kind: KindPrefer, Text: "偏好简短"}})
	rows, _ := svc.List(ctx, 4)
	if len(rows) != 1 {
		t.Fatalf("准备数据失败")
	}
	if err := svc.Update(ctx, 4, rows[0].ID, "偏好非常简短，最好三句以内", KindPrefer); err != nil {
		t.Fatalf("修改失败: %v", err)
	}
	after, _ := svc.List(ctx, 4)
	if !after[0].Pinned {
		t.Error("用户改过的记忆应当固定")
	}
	if after[0].Text != "偏好非常简短，最好三句以内" {
		t.Errorf("内容没更新: %s", after[0].Text)
	}
}

// TestDeleteOwnership 不能删别人的记忆。
func TestDeleteOwnership(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 5, 1, []Additions{{Kind: KindOther, Text: "秘密"}})
	rows, _ := svc.List(ctx, 5)
	if err := svc.Delete(ctx, 6, rows[0].ID); err == nil {
		t.Fatal("跨用户删除应当失败")
	}
	if items, _ := svc.List(ctx, 5); len(items) != 1 {
		t.Error("数据被误删")
	}
}

// TestNilServiceSafe 未装配 Memory 时接口必须安全降级。
//
// 这个坑真实发生过：服务写好了、单测全绿，但 Memory 没接进 router 的 Deps，
// 线上接口一直返回「0 条 / 未启用」，看起来像功能没生效。单测直接调 service
// 绕过了装配层，所以要用 nil 明确覆盖这条路径。
func TestNilServiceSafe(t *testing.T) {
	var svc *Service
	ctx := context.Background()
	svc.MarkDirty(ctx, 1) // 不能 panic
	svc.FinishRun(ctx, 1, "")
	if got := svc.Prompt(ctx, 1); got != "" {
		t.Errorf("nil 服务不应产出提示词: %s", got)
	}
	if rows, err := svc.List(ctx, 1); err != nil || rows != nil {
		t.Errorf("nil 服务 List 应返回空: %v %v", rows, err)
	}
	if users, err := svc.PendingUsers(ctx, 0, 10); err != nil || users != nil {
		t.Errorf("nil 服务 PendingUsers 应返回空: %v %v", users, err)
	}
	if _, err := svc.Apply(ctx, 1, 1, []Additions{{Kind: KindOther, Text: "x"}}); err != nil {
		t.Errorf("nil 服务 Apply 不应报错: %v", err)
	}
}
