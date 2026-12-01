package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testSecret = "test-secret-for-store"

// newTestService 建一个独立内存库。
func newTestService(t *testing.T) *Service {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(db, testSecret)
}

// TestSetAndGet 写入后能原样读回，且库里存的是密文。
func TestSetAndGet(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	const value = "session=abc123; token=xyz"
	if _, err := svc.Set(ctx, 1, "mcp.github.cookie", value, "GitHub 登录态"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, note, err := svc.Get(ctx, 1, "mcp.github.cookie")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != value {
		t.Fatalf("value = %q, want %q", got, value)
	}
	if note != "GitHub 登录态" {
		t.Fatalf("note = %q", note)
	}
	// 落库的必须是密文，不能直接读到明文
	var entry Entry
	if err := svc.db.Where("user_id = ? AND key = ?", 1, "mcp.github.cookie").First(&entry).Error; err != nil {
		t.Fatalf("find entry: %v", err)
	}
	if strings.Contains(entry.Value, "abc123") {
		t.Fatal("value must be encrypted at rest")
	}
}

// TestKeyValidation 非法键名一律拒绝。
func TestKeyValidation(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, key := range []string{"", " has space", "中文键", "-leading-dash", strings.Repeat("a", 129)} {
		if _, err := svc.Set(ctx, 1, key, "v", ""); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("key %q should be rejected, got %v", key, err)
		}
	}
	// 合法前缀形态应当通过
	if _, err := svc.Set(ctx, 1, "mcp/github:cookie-1", "v", ""); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
}

// TestValueLimits 空值与超大值被拒绝。
func TestValueLimits(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Set(ctx, 1, "k", "", ""); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("empty value should be rejected, got %v", err)
	}
	big := strings.Repeat("x", MaxValueBytes+1)
	if _, err := svc.Set(ctx, 1, "k", big, ""); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("oversized value should be rejected, got %v", err)
	}
}

// TestQuota 总量超过 1MB 时拒绝，但覆盖同一个键不重复占用。
func TestQuota(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	chunk := strings.Repeat("x", 60<<10) // 每条约 60KB，1MB 约能放 17 条
	for i := 0; i < 18; i++ {
		key := "blob." + string(rune('a'+i))
		_, err := svc.Set(ctx, 1, key, chunk, "")
		if err != nil && !errors.Is(err, ErrQuota) {
			t.Fatalf("unexpected error at %d: %v", i, err)
		}
		if errors.Is(err, ErrQuota) {
			usage, _ := svc.Usage(ctx, 1)
			if usage.Used+int64(len(chunk)) <= QuotaBytes {
				t.Fatalf("quota rejected too early: used %d", usage.Used)
			}
			return
		}
	}
	t.Fatal("quota was never enforced")
}

// TestOverwriteDoesNotConsumeExtraQuota 反复覆盖同一个键不应把配额吃光。
func TestOverwriteDoesNotConsumeExtraQuota(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	chunk := strings.Repeat("y", 60<<10) // 60KB，低于单条上限
	for i := 0; i < 10; i++ {            // 写 10 次 = 600KB，若按累加则已占满
		if _, err := svc.Set(ctx, 1, "big", chunk, ""); err != nil {
			t.Fatalf("overwrite %d failed: %v", i, err)
		}
	}
	usage, err := svc.Usage(ctx, 1)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.Used != int64(len(chunk)) {
		t.Fatalf("used = %d, want %d", usage.Used, len(chunk))
	}
}

// TestIsolation 不同用户之间互不可见。
func TestIsolation(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Set(ctx, 1, "k", "user1", ""); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, _, err := svc.Get(ctx, 2, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user get should fail, got %v", err)
	}
	if err := svc.Delete(ctx, 2, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete should fail, got %v", err)
	}
	// 用户 2 写同名键不影响用户 1
	if _, err := svc.Set(ctx, 2, "k", "user2", ""); err != nil {
		t.Fatalf("set user2: %v", err)
	}
	if got, _, _ := svc.Get(ctx, 1, "k"); got != "user1" {
		t.Fatalf("user1 value changed to %q", got)
	}
}

// TestListAndPrefix 列表带前缀过滤，且不返回明文。
func TestListAndPrefix(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, key := range []string{"mcp.a", "mcp.b", "token.c"} {
		if _, err := svc.Set(ctx, 1, key, "secret-value", ""); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	all, err := svc.List(ctx, 1, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("list all = %d, want 3", len(all))
	}
	filtered, err := svc.List(ctx, 1, "mcp.")
	if err != nil {
		t.Fatalf("list prefix: %v", err)
	}
	if len(filtered) != 2 {
		t.Fatalf("prefix list = %d, want 2", len(filtered))
	}
	for _, info := range filtered {
		if strings.Contains(info.Key, "secret") || info.Size == 0 {
			t.Fatalf("unexpected info: %+v", info)
		}
	}
}

// TestDelete 删除后读不到，再删报不存在。
func TestDelete(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Set(ctx, 1, "k", "v", ""); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := svc.Delete(ctx, 1, "k"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := svc.Get(ctx, 1, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete should fail, got %v", err)
	}
	if err := svc.Delete(ctx, 1, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete should report not found, got %v", err)
	}
	// 删除后配额应当释放
	usage, _ := svc.Usage(ctx, 1)
	if usage.Used != 0 {
		t.Fatalf("used after delete = %d, want 0", usage.Used)
	}
}

// TestGetRejectsCrossUser 别人读不到我的值（详情接口最容易漏鉴权）。
func TestGetRejectsCrossUser(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Set(ctx, 1, "secret.key", "only-for-user-1", ""); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, _, err := svc.Get(ctx, 2, "secret.key"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user get must fail, got %v", err)
	}
	// 用户 2 写同名键后，用户 1 的值不受影响
	if _, err := svc.Set(ctx, 2, "secret.key", "user-2-value", ""); err != nil {
		t.Fatalf("set user2: %v", err)
	}
	got, _, err := svc.Get(ctx, 1, "secret.key")
	if err != nil || got != "only-for-user-1" {
		t.Fatalf("user1 value = %q err = %v", got, err)
	}
}

// TestSlashInKey 键名允许 `/`，服务层必须原样存取。
// 注意：HTTP 层不能把这种键放进路径（Gin 按解码后的 Path 拆段会 404），
// 所以详情与删除接口用 ?key= 查询参数，见 apis/c/store.go。
func TestSlashInKey(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	const key = "mcp/forum/session"
	if _, err := svc.Set(ctx, 1, key, "cookie-value", "含斜杠的键"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, _, err := svc.Get(ctx, 1, key)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != "cookie-value" {
		t.Fatalf("value = %q", got)
	}
	if err := svc.Delete(ctx, 1, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
}
