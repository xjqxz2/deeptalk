package chat

import (
	"context"
	"testing"

	"deeptalk/internal/provider"
	"deeptalk/internal/setting"
	"deeptalk/internal/user"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newModelTestService 造一个只含厂商/模型表的库，用来验证模型选择优先级。
func newModelTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/m.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := provider.Migrate(db); err != nil {
		t.Fatalf("migrate provider: %v", err)
	}
	providers := provider.NewService(db, "test-secret-key-for-encryption", false, setting.NewService(db), nil)
	return NewService(db, providers, nil, nil, nil, nil, Config{}), db
}

// seedModels 建一个厂商 + 两个模型：全局默认 1，另一个 2。
func seedModels(t *testing.T, db *gorm.DB) {
	t.Helper()
	p := &provider.Provider{Name: "假厂商", Code: "fake", BaseURL: "http://127.0.0.1:1/v1", APIStyle: "chat", Enabled: true}
	if err := db.Create(p).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}
	for index, modelID := range []string{"default-model", "other-model"} {
		m := &provider.Model{
			ProviderID:  p.ID,
			ModelID:     modelID,
			DisplayName: modelID,
			Enabled:     true,
			IsDefault:   index == 0,
		}
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create model: %v", err)
		}
	}
}

// TestResolveModelPriority 验证优先级：管理员指定 > 用户自选 > 平台默认。
func TestResolveModelPriority(t *testing.T) {
	svc, db := newModelTestService(t)
	seedModels(t, db)
	ctx := context.Background()

	var def, other provider.Model
	db.Where("model_id = ?", "default-model").First(&def)
	db.Where("model_id = ?", "other-model").First(&other)

	// 1) 什么都没指定 → 平台默认
	model, _, err := svc.resolveModel(ctx, &user.User{}, 0)
	if err != nil {
		t.Fatalf("解析默认模型失败: %v", err)
	}
	if model.ModelID != "default-model" {
		t.Errorf("无指定时应走默认，实际 %s", model.ModelID)
	}

	// 2) 用户自选 → 用户的选择
	model, _, err = svc.resolveModel(ctx, &user.User{}, other.ID)
	if err != nil {
		t.Fatalf("解析用户选择失败: %v", err)
	}
	if model.ModelID != "other-model" {
		t.Errorf("用户自选应生效，实际 %s", model.ModelID)
	}

	// 3) 管理员指定 → 覆盖用户的选择
	model, _, err = svc.resolveModel(ctx, &user.User{PinnedModelID: def.ID}, other.ID)
	if err != nil {
		t.Fatalf("解析指定模型失败: %v", err)
	}
	if model.ModelID != "default-model" {
		t.Errorf("管理员指定应覆盖用户自选，实际 %s", model.ModelID)
	}

	// 4) 指定的模型不存在 → 回退平台默认，不能把用户卡死
	model, _, err = svc.resolveModel(ctx, &user.User{PinnedModelID: 99999}, 0)
	if err != nil {
		t.Fatalf("指定模型失效时应回退: %v", err)
	}
	if model.ModelID != "default-model" {
		t.Errorf("模型失效应回退默认，实际 %s", model.ModelID)
	}
}
