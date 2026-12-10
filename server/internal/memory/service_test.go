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

// TestInjectSwitchHidesPrompt 注入开关关掉后，记忆不再进提示词。
func TestInjectSwitchHidesPrompt(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 2, 1, []Additions{{Kind: KindProfile, Text: "养了一只猫"}})
	if svc.Prompt(ctx, 2) == "" {
		t.Fatal("默认应当注入")
	}
	if err := svc.SetInject(ctx, 2, false); err != nil {
		t.Fatalf("关闭注入失败: %v", err)
	}
	if got := svc.Prompt(ctx, 2); got != "" {
		t.Errorf("关闭注入后不该出现在提示词里，实际还有: %s", got)
	}
	// 记忆本身保留
	items, _ := svc.List(ctx, 2)
	if len(items) != 1 {
		t.Errorf("关闭注入不该删数据，实际 %d 条", len(items))
	}
	// 重新打开就恢复
	if err := svc.SetInject(ctx, 2, true); err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	if svc.Prompt(ctx, 2) == "" {
		t.Error("重新打开后应当恢复注入")
	}
}

// TestAutoLearnIndependentFromInject 自动学习与注入是两个独立开关。
//
// 关掉自动学习只是不再记新的，已有记忆照样注入——用户可能只想停止学习。
func TestAutoLearnIndependentFromInject(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Apply(ctx, 7, 1, []Additions{{Kind: KindProfile, Text: "养了一只狗"}})
	if err := svc.SetEnabled(ctx, 7, false); err != nil {
		t.Fatalf("关闭自动学习失败: %v", err)
	}
	if svc.Prompt(ctx, 7) == "" {
		t.Error("只关自动学习时，已有记忆仍应注入")
	}
	profile, _ := svc.Profile(ctx, 7)
	if profile.Enabled {
		t.Error("自动学习没关掉")
	}
	if !profile.Inject {
		t.Error("关自动学习不该顺带关掉注入")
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

// TestUserIsolation 记忆必须严格按用户隔离。
//
// 这是产品红线：两个人的记忆串了，等于把别人的生活细节告诉他。
// 覆盖读、写、改、删、以及注入提示词的全路径。
func TestUserIsolation(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	// 甲写了两条，乙写了一条
	if _, err := svc.Apply(ctx, 1, 1, []Additions{
		{Kind: KindProfile, Text: "甲：在宁波做后端"},
		{Kind: KindPrefer, Text: "甲：喜欢简洁"},
	}); err != nil {
		t.Fatalf("甲写入失败: %v", err)
	}
	if _, err := svc.Apply(ctx, 2, 2, []Additions{
		{Kind: KindProfile, Text: "乙：在上海做设计"},
	}); err != nil {
		t.Fatalf("乙写入失败: %v", err)
	}

	// 1) 列表各自只看到自己的
	a, _ := svc.List(ctx, 1)
	b, _ := svc.List(ctx, 2)
	if len(a) != 2 || len(b) != 1 {
		t.Fatalf("条数不对: 甲=%d 乙=%d", len(a), len(b))
	}
	for _, item := range b {
		if strings.Contains(item.Text, "甲") {
			t.Fatal("乙看到了甲的记忆")
		}
	}

	// 2) 提示词只含自己的
	if p := svc.Prompt(ctx, 1); strings.Contains(p, "乙") {
		t.Error("甲的提示词里混进了乙的记忆")
	}
	if p := svc.Prompt(ctx, 2); strings.Contains(p, "甲") {
		t.Error("乙的提示词里混进了甲的记忆")
	}

	// 3) 不能改别人的
	var bItem Memory
	bItem = b[0]
	if err := svc.Update(ctx, 1, bItem.ID, "甲篡改乙的记忆", KindOther); err != nil {
		t.Fatalf("update 不该报错，但也不该生效: %v", err)
	}
	after, _ := svc.List(ctx, 2)
	if after[0].Text != bItem.Text {
		t.Error("乙的记忆被甲改掉了")
	}

	// 4) 不能删别人的
	if err := svc.Delete(ctx, 1, bItem.ID); err == nil {
		t.Error("跨用户删除应当返回错误")
	}
	if rows, _ := svc.List(ctx, 2); len(rows) != 1 {
		t.Error("乙的记忆被甲删掉了")
	}

	// 5) 注入开关互不影响
	if err := svc.SetInject(ctx, 1, false); err != nil {
		t.Fatalf("关闭甲的注入失败: %v", err)
	}
	p1, _ := svc.Profile(ctx, 1)
	p2, _ := svc.Profile(ctx, 2)
	if p1.Inject {
		t.Error("甲的注入没关掉")
	}
	if !p2.Inject {
		t.Error("关甲的注入把乙也关了")
	}
	if svc.Prompt(ctx, 1) != "" {
		t.Error("甲关闭注入后仍注入了记忆")
	}
	if svc.Prompt(ctx, 2) == "" {
		t.Error("乙不该受影响")
	}
}

// TestStyleRenderedAsBehavior 风格要单独成段、写在事实之前，并且是行为口径。
//
// 风格如果混在普通事实里，模型会当成一条资料，回答照样长篇大论——
// 这条测试就是钉住「风格影响表达方式」这个语义。
func TestStyleRenderedAsBehavior(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Apply(ctx, 8, 1, []Additions{
		{Kind: KindStyle, Text: "回答直接给结论，不要开场客套"},
		{Kind: KindProfile, Text: "在宁波做后端开发"},
	}); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	prompt := svc.Prompt(ctx, 8)
	styleAt := strings.Index(prompt, "说话习惯")
	factAt := strings.Index(prompt, "你记得的他")
	if styleAt < 0 {
		t.Fatal("风格没有单独成段")
	}
	if factAt < 0 {
		t.Fatal("事实段缺失")
	}
	if styleAt > factAt {
		t.Error("风格段应当出现在事实之前")
	}
	if !strings.Contains(prompt, "不要说出来") {
		t.Error("缺少「不要说出来」的口径，容易让模型念出设定")
	}
	// 风格条目不能同时出现在事实段里（避免重复）
	facts := prompt[factAt:]
	if strings.Contains(facts, "不要开场客套") {
		t.Error("风格条目在事实段里重复出现了")
	}
}

// TestStyleCap 风格条目要有上限，否则越攒越矛盾。
func TestStyleCap(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	items := make([]Additions, 0, MaxStyleItems+6)
	for i := 0; i < MaxStyleItems+6; i++ {
		items = append(items, Additions{Kind: KindStyle, Text: "风格条目" + strings.Repeat("y", i+1)})
	}
	if _, err := svc.Apply(ctx, 9, 1, items); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	rows, _ := svc.List(ctx, 9)
	styleCount := 0
	for _, row := range rows {
		if row.Kind == KindStyle {
			styleCount++
		}
	}
	if styleCount > MaxStyleItems {
		t.Errorf("风格条目超过上限: %d > %d", styleCount, MaxStyleItems)
	}
}
