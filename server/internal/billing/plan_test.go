package billing

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestUnlimitedPlanHasNoLimits 无限版必须真的不限：所有上限为 0，Check 永远放行。
func TestUnlimitedPlanHasNoLimits(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/b.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	ctx := context.Background()

	plan, err := svc.PlanByCode(ctx, PlanUnlimited)
	if err != nil {
		t.Fatalf("无限版读不到: %v", err)
	}
	if plan.Code != PlanUnlimited {
		t.Fatalf("回退了：%s", plan.Code)
	}
	if plan.LimitShort != 0 || plan.LimitWeek != 0 || plan.LimitMonth != 0 || plan.SpendLimitCents != 0 {
		t.Fatalf("无限版不该有上限: %+v", plan)
	}

	// 造大量用量，无限版仍然放行
	for i := 0; i < 500; i++ {
		if err := svc.Record(ctx, Event{UserID: 42, CostMilliCents: 1000}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Check(ctx, PlanUnlimited, 42); err != nil {
		t.Fatalf("无限版被拦住了: %v", err)
	}
	// 同一批用量若按免费版就应被拦（确保测试有区分度）
	if _, err := svc.Check(ctx, PlanFree, 42); err == nil {
		t.Error("免费版在 500 次后应当被拦，说明测试没有区分度")
	}
}

// TestPlanExists 切套餐用的存在性校验：不存在的编码必须报不存在。
func TestPlanExists(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(t.TempDir()+"/p.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	ctx := context.Background()
	for _, code := range []string{"free", "pro", "ultimate", "unlimited"} {
		if ok, err := svc.PlanExists(ctx, code); err != nil || !ok {
			t.Errorf("%s 应当存在: ok=%v err=%v", code, ok, err)
		}
	}
	// 历史上 oneof 允许过 team，但表里没有，必须被判为不存在
	if ok, err := svc.PlanExists(ctx, "team"); err != nil || ok {
		t.Errorf("team 不该被判为存在: ok=%v err=%v", ok, err)
	}
}
