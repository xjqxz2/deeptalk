package push

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTestService 建一个临时库上的推送服务。
func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/p.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(db, Config{Secret: "test-secret-0123456789", Subject: "https://example.com"}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
}

// TestVAPIDKeyRoundTrip 守住 VAPID 私钥的加解密。
//
// 这里曾经把 EncryptAPIKey 的参数传反（它的签名是 secret 在前），
// 结果订阅成功、推送时才发现私钥解不开——只有真正推一条才暴露。
func TestVAPIDKeyRoundTrip(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	publicKey, err := svc.PublicKey(ctx)
	if err != nil {
		t.Fatalf("生成公钥失败: %v", err)
	}
	if len(publicKey) < 80 {
		t.Fatalf("公钥长度异常: %d", len(publicKey))
	}

	// 关键：私钥必须能解出来，且是合法的 VAPID 私钥
	_, privateKey, err := svc.privateKey(ctx)
	if err != nil {
		t.Fatalf("私钥解密失败（参数顺序或密钥不对）: %v", err)
	}
	if len(privateKey) < 40 {
		t.Fatalf("私钥长度异常: %d", len(privateKey))
	}
}

// TestVAPIDKeyStable 密钥必须持久化：重启后复用同一对，
// 否则所有已订阅设备都会失效。
func TestVAPIDKeyStable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/p.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cfg := Config{Secret: "test-secret-0123456789", Subject: "https://example.com"}
	first := NewService(db, cfg, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	key1, err := first.PublicKey(context.Background())
	if err != nil {
		t.Fatalf("第一次生成失败: %v", err)
	}
	// 模拟重启：新 Service 读库里的密钥
	second := NewService(db, cfg, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	key2, err := second.PublicKey(context.Background())
	if err != nil {
		t.Fatalf("第二次读取失败: %v", err)
	}
	if key1 != key2 {
		t.Fatal("重启后公钥变了，所有订阅都会失效")
	}
}

// TestSubscribeValidation 端点必须是 https，且必填项齐全。
func TestSubscribeValidation(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	cases := []struct{ name, endpoint, p256dh, auth string }{
		{"缺端点", "", "k", "a"},
		{"缺密钥", "https://p.example.com/1", "", "a"},
		{"非 https", "http://p.example.com/1", "k", "a"},
		{"任意 URL", "https://evil.example.com/very/large/path", "k", "a"},
	}
	for _, item := range cases {
		if item.name == "任意 URL" {
			// https 端点本身是合法的（推送端点形态就是这样），应当接受
			if err := svc.Subscribe(ctx, 1, item.endpoint, item.p256dh, item.auth, "ua"); err != nil {
				t.Errorf("合法的 https 端点不应被拒: %v", err)
			}
			continue
		}
		if err := svc.Subscribe(ctx, 1, item.endpoint, item.p256dh, item.auth, "ua"); err == nil {
			t.Errorf("%s 应当被拒绝", item.name)
		}
	}
}
